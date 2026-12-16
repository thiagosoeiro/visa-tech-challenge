package postgres_test

import (
	"io/fs"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/migrate"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/postgres"
)

// newDatabaseAtSchema1 is newDatabase with only migration 0001 applied, as a
// database deployed before the account balance existed.
func newDatabaseAtSchema1(t *testing.T) *bun.DB {
	t.Helper()
	db := newDatabase(t)
	const path = "migrations/0001_create_schema.tx.up.sql"
	data, err := fs.ReadFile(postgres.MigrationFiles, path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	migrations := migrate.NewMigrations()
	if err := migrations.Discover(fstest.MapFS{path: {Data: data}}); err != nil {
		t.Fatalf("discover migration 0001: %v", err)
	}
	migrator := migrate.NewMigrator(db, migrations)
	if err := migrator.Init(t.Context()); err != nil {
		t.Fatalf("create migration tables: %v", err)
	}
	if _, err := migrator.Migrate(t.Context()); err != nil {
		t.Fatalf("apply migration 0001: %v", err)
	}
	return db
}

func TestMigration0002BackfillsBalancesFromRecordedTransactions(t *testing.T) {
	t.Parallel()
	db := newDatabaseAtSchema1(t)
	mustExec(t, db, "INSERT INTO accounts (id, document_number) VALUES (1, '11111111111'), (2, '22222222222'), (3, '33333333333')")
	mustExec(t, db, `INSERT INTO transactions (account_id, operation_type_id, amount, event_date)
		VALUES (1, 4, 10000, now()), (1, 1, -3050, now()), (3, 4, 5, now())`)

	if err := postgres.Migrate(t.Context(), db); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	var balances []int64
	if err := db.NewSelect().Table("accounts").Column("balance").Order("id").Scan(t.Context(), &balances); err != nil {
		t.Fatalf("select balances: %v", err)
	}
	if want := []int64{6950, 0, 5}; !slices.Equal(balances, want) {
		t.Errorf("balances = %v, want %v", balances, want)
	}
}

func TestMigration0002FailsOnAnAccountThatRecordedMoreDebitsThanCredits(t *testing.T) {
	t.Parallel()
	db := newDatabaseAtSchema1(t)
	mustExec(t, db, "INSERT INTO accounts (id, document_number) VALUES (1, '11111111111')")
	mustExec(t, db, "INSERT INTO transactions (account_id, operation_type_id, amount, event_date) VALUES (1, 1, -100, now())")

	err := postgres.Migrate(t.Context(), db)

	if got := sqlState(err); got != checkViolation {
		t.Fatalf("Migrate() SQLSTATE = %q (err %v), want %q", got, err, checkViolation)
	}
	if got := appliedMigrations(t, db); !slices.Equal(got, []string{"0001"}) {
		t.Errorf("applied migrations = %v, want [0001]: 0002 must roll back whole", got)
	}
}
