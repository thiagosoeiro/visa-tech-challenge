package postgres_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/driver/pgdriver"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
	"github.com/thiagosoeiro/visa-tech-challenge/internal/postgres"
)

func TestOpenRejectsMalformedDSNWithoutLeakingIt(t *testing.T) {
	t.Parallel()
	const secret = "s3cret"
	_, err := postgres.Open(t.Context(), "postgres://ledger:"+secret+"@localhost:notaport/ledger")
	if err == nil {
		t.Fatal("Open() error = nil, want a DSN error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("Open() error %q leaks the password", err)
	}
}

func TestOpenFailsWhenTheServerIsUnreachable(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// Port 1 (tcpmux) has no PostgreSQL listening on any developer or CI machine.
	_, err := postgres.Open(ctx, "postgres://ledger:ledger@127.0.0.1:1/ledger?sslmode=disable")
	if err == nil {
		t.Fatal("Open() error = nil, want a ping error")
	}
}

func TestMigrateAppliesOnAFreshDatabaseAndASecondRunIsANoOp(t *testing.T) {
	t.Parallel()
	db := newDatabase(t)

	for run := 1; run <= 2; run++ {
		if err := postgres.Migrate(t.Context(), db); err != nil {
			t.Fatalf("Migrate() run %d error = %v", run, err)
		}
		if got := appliedMigrations(t, db); !slices.Equal(got, []string{"0001", "0002"}) {
			t.Fatalf("after run %d applied migrations = %v, want [0001 0002]", run, got)
		}
	}
	for _, table := range []string{"accounts", "operation_types", "transactions"} {
		var exists bool
		if err := db.QueryRowContext(t.Context(), "SELECT to_regclass(?) IS NOT NULL", table).Scan(&exists); err != nil || !exists {
			t.Errorf("table %s exists = %v (err %v), want true", table, exists, err)
		}
	}
}

func TestMigrateIsSafeToRunConcurrently(t *testing.T) {
	t.Parallel()
	dsn := newDatabaseDSN(t)

	// One pool per runner, like service instances starting at the same time.
	const runners = 5
	errs := make([]error, runners)
	var wg sync.WaitGroup
	for i := range runners {
		db := openDatabase(t, dsn)
		wg.Go(func() { errs[i] = postgres.Migrate(t.Context(), db) })
	}
	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		t.Fatalf("concurrent Migrate() error = %v", err)
	}
	if got := appliedMigrations(t, openDatabase(t, dsn)); !slices.Equal(got, []string{"0001", "0002"}) {
		t.Errorf("applied migrations = %v, want [0001 0002]", got)
	}
}

func TestMigrateFailsOnAClosedDatabase(t *testing.T) {
	t.Parallel()
	db := newDatabase(t)
	if err := db.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if err := postgres.Migrate(t.Context(), db); err == nil {
		t.Fatal("Migrate() error = nil, want an error")
	}
}

func TestOperationTypesTableMatchesTheDomain(t *testing.T) {
	t.Parallel()
	db := newMigratedDatabase(t)

	type row struct {
		ID          int64
		Description string
	}
	var got []row
	if err := db.NewSelect().Table("operation_types").Column("id", "description").Order("id").Scan(t.Context(), &got); err != nil {
		t.Fatalf("select operation_types: %v", err)
	}

	var want []row
	for _, opType := range ledger.OperationTypes() {
		want = append(want, row{ID: int64(opType), Description: opType.Description()})
	}
	if !slices.Equal(got, want) {
		t.Errorf("operation_types rows = %v, want %v", got, want)
	}
}

// SQLSTATE codes of the integrity violations the schema must raise.
const (
	foreignKeyViolation = "23503"
	uniqueViolation     = "23505"
	checkViolation      = "23514"
)

func TestSchemaConstraints(t *testing.T) {
	t.Parallel()
	db := newMigratedDatabase(t)
	fingerprint := strings.Repeat("a", 64)
	mustExec(t, db, "INSERT INTO accounts (id, document_number) VALUES (1, '12345678900')")
	mustExec(t, db, `INSERT INTO transactions (account_id, operation_type_id, amount, event_date, idempotency_key, request_fingerprint)
		VALUES (1, 4, 100, now(), 'taken-key', ?)`, fingerprint)

	const insertTransaction = `INSERT INTO transactions (account_id, operation_type_id, amount, event_date, idempotency_key, request_fingerprint)
		VALUES (?, ?, ?, now(), ?, ?)`
	tests := []struct {
		name      string
		query     string
		args      []any
		wantState string // "" when the statement must succeed
	}{
		{name: "debit without key", query: insertTransaction, args: []any{1, 1, -5000, nil, nil}},
		{name: "credit with key and fingerprint", query: insertTransaction, args: []any{1, 4, 5000, "new-key", fingerprint}},
		{name: "zero amount", query: insertTransaction, args: []any{1, 1, 0, nil, nil}, wantState: checkViolation},
		{name: "key without fingerprint", query: insertTransaction, args: []any{1, 1, -100, "lonely-key", nil}, wantState: checkViolation},
		{name: "fingerprint without key", query: insertTransaction, args: []any{1, 1, -100, nil, fingerprint}, wantState: checkViolation},
		{name: "duplicate idempotency key", query: insertTransaction, args: []any{1, 4, 100, "taken-key", fingerprint}, wantState: uniqueViolation},
		{name: "unknown account", query: insertTransaction, args: []any{999, 1, -100, nil, nil}, wantState: foreignKeyViolation},
		{name: "unknown operation type", query: insertTransaction, args: []any{1, 5, -100, nil, nil}, wantState: foreignKeyViolation},
		{name: "duplicate document number", query: "INSERT INTO accounts (document_number) VALUES ('12345678900')", wantState: uniqueViolation},
		{name: "negative balance", query: "UPDATE accounts SET balance = -1 WHERE id = 1", wantState: checkViolation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := db.ExecContext(t.Context(), tt.query, tt.args...)
			if got := sqlState(err); got != tt.wantState {
				t.Errorf("SQLSTATE = %q (err %v), want %q", got, err, tt.wantState)
			}
		})
	}
}

func appliedMigrations(t *testing.T, db *bun.DB) []string {
	t.Helper()
	var names []string
	if err := db.NewSelect().Table("bun_migrations").Column("name").Order("name").Scan(t.Context(), &names); err != nil {
		t.Fatalf("select applied migrations: %v", err)
	}
	return names
}

// sqlState is the PostgreSQL error code carried by err, or "" for no error.
func sqlState(err error) string {
	if err == nil {
		return ""
	}
	var pgErr pgdriver.Error
	if !errors.As(err, &pgErr) {
		return "not a postgres error: " + err.Error()
	}
	return pgErr.Field('C')
}
