package postgres_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/uptrace/bun"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
	"github.com/thiagosoeiro/visa-tech-challenge/internal/postgres"
)

// transactionFixture is a migrated database with one account and a
// transaction repository on it.
type transactionFixture struct {
	db      *bun.DB
	repo    *postgres.TransactionRepository
	account ledger.Account
}

func newTransactionFixture(t *testing.T) transactionFixture {
	t.Helper()
	db := newMigratedDatabase(t)
	account, err := postgres.NewAccountRepository(db).Create(t.Context(), mustDocumentNumber(t, "12345678900"))
	if err != nil {
		t.Fatalf("setup account: %v", err)
	}
	return transactionFixture{db: db, repo: postgres.NewTransactionRepository(db), account: account}
}

func mustTransaction(t *testing.T, accountID int64, opType ledger.OperationType, amount ledger.Amount, eventDate time.Time) ledger.Transaction {
	t.Helper()
	tx, err := ledger.NewTransaction(accountID, opType, amount, eventDate)
	if err != nil {
		t.Fatalf("NewTransaction() error = %v", err)
	}
	return tx
}

func mustKey(t *testing.T, text string) *ledger.IdempotencyKey {
	t.Helper()
	key, err := ledger.ParseIdempotencyKey(text)
	if err != nil {
		t.Fatalf("ParseIdempotencyKey(%q) error = %v", text, err)
	}
	return &key
}

// eventDate has nanoseconds, so it also proves the documented truncation.
var eventDate = time.Date(2026, 12, 9, 13, 45, 30, 123456789, time.FixedZone("BRT", -3*60*60))

func TestTransactionRepositoryCreateWithoutKey(t *testing.T) {
	t.Parallel()
	f := newTransactionFixture(t)
	tx := mustTransaction(t, f.account.ID, ledger.NormalPurchase, 5075, eventDate)

	stored, replayed, _, err := f.repo.Create(t.Context(), tx, nil, tx.Fingerprint())
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if stored.ID <= 0 || replayed {
		t.Fatalf("Create() = %+v, replayed %v; want a positive id and no replay", stored, replayed)
	}

	second, _, _, err := f.repo.Create(t.Context(), tx, nil, tx.Fingerprint())
	if err != nil {
		t.Fatalf("second Create() error = %v", err)
	}
	if second.ID == stored.ID {
		t.Errorf("two keyless inserts share id %d, want two rows", stored.ID)
	}

	var keys int
	if err := f.db.NewSelect().Table("transactions").ColumnExpr("count(idempotency_key)").Scan(t.Context(), &keys); err != nil {
		t.Fatalf("count keys: %v", err)
	}
	if keys != 0 {
		t.Errorf("%d rows store a key, want none for keyless inserts", keys)
	}
}

func TestTransactionRepositoryCreateWithKeyThenReplay(t *testing.T) {
	t.Parallel()
	f := newTransactionFixture(t)
	tx := mustTransaction(t, f.account.ID, ledger.Withdrawal, 12345, eventDate)
	key := mustKey(t, "order-42")

	first, replayed, fingerprint, err := f.repo.Create(t.Context(), tx, key, tx.Fingerprint())
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if first.ID <= 0 || replayed || fingerprint != tx.Fingerprint() {
		t.Fatalf("Create() = %+v, replayed %v, fingerprint %q; want a new row with the request fingerprint", first, replayed, fingerprint)
	}

	// A different request under the same key still gets the original back,
	// with the stored fingerprint so the caller can detect the mismatch.
	other := mustTransaction(t, f.account.ID, ledger.CreditVoucher, 1, eventDate.Add(time.Hour))
	tests := []struct {
		name string
		tx   ledger.Transaction
	}{
		{name: "same request", tx: tx},
		{name: "different request", tx: other},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			again, replayed, fingerprint, err := f.repo.Create(t.Context(), tt.tx, key, tt.tx.Fingerprint())
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if !replayed || again != first || fingerprint != tx.Fingerprint() {
				t.Errorf("Create() = %+v, replayed %v, fingerprint %q; want %+v, true, %q", again, replayed, fingerprint, first, tx.Fingerprint())
			}
		})
	}
}

func TestTransactionRepositoryRoundTripsAmountAndEventDate(t *testing.T) {
	t.Parallel()
	wantDate := time.Date(2026, 12, 9, 16, 45, 30, 123456000, time.UTC)
	tests := []struct {
		name       string
		opType     ledger.OperationType
		wantAmount ledger.Amount
	}{
		{name: "debit is stored negative", opType: ledger.PurchaseWithInstallments, wantAmount: -999999},
		{name: "credit is stored positive", opType: ledger.CreditVoucher, wantAmount: 999999},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newTransactionFixture(t) // its own account: a credit must not touch the other case's debit
			tx := mustTransaction(t, f.account.ID, tt.opType, 999999, eventDate)
			key := mustKey(t, fmt.Sprintf("round-trip-%d", tt.opType))

			created, _, _, err := f.repo.Create(t.Context(), tx, key, tx.Fingerprint())
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			// The replay reads the row back from the database.
			read, _, _, err := f.repo.Create(t.Context(), tx, key, tx.Fingerprint())
			if err != nil {
				t.Fatalf("replay Create() error = %v", err)
			}
			for _, got := range []ledger.Transaction{created, read} {
				if got.Amount != tt.wantAmount || !got.EventDate.Equal(wantDate) || got.EventDate.Location() != time.UTC {
					t.Errorf("transaction = %+v, want amount %d and event date %v in UTC", got, tt.wantAmount, wantDate)
				}
			}
			if read != created {
				t.Errorf("read back %+v, want exactly %+v", read, created)
			}

			var stored int64
			if err := f.db.NewSelect().Table("transactions").Column("amount").Where("id = ?", created.ID).Scan(t.Context(), &stored); err != nil {
				t.Fatalf("select amount: %v", err)
			}
			if ledger.Amount(stored) != tt.wantAmount {
				t.Errorf("stored amount = %d, want %d", stored, tt.wantAmount)
			}
		})
	}
}

func TestTransactionRepositoryCreateConcurrentReplays(t *testing.T) {
	t.Parallel()
	f := newTransactionFixture(t)
	tx := mustTransaction(t, f.account.ID, ledger.NormalPurchase, 100, eventDate)
	key := mustKey(t, "same-key-for-everyone")

	const callers = 20
	type result struct {
		id       int64
		replayed bool
		err      error
	}
	results := make([]result, callers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			<-start
			stored, replayed, _, err := f.repo.Create(t.Context(), tx, key, tx.Fingerprint())
			results[i] = result{id: stored.ID, replayed: replayed, err: err}
		})
	}
	close(start)
	wg.Wait()

	originals := 0
	for i, r := range results {
		if r.err != nil {
			t.Fatalf("caller %d: Create() error = %v", i, r.err)
		}
		if r.id != results[0].id {
			t.Errorf("caller %d got id %d, want %d like caller 0", i, r.id, results[0].id)
		}
		if !r.replayed {
			originals++
		}
	}
	if originals != 1 {
		t.Errorf("%d callers inserted, want exactly 1 and %d replays", originals, callers-1)
	}

	var rows int
	if err := f.db.NewSelect().Table("transactions").ColumnExpr("count(*)").Scan(t.Context(), &rows); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if rows != 1 {
		t.Errorf("%d rows stored, want 1", rows)
	}
}

func TestTransactionRepositoryErrors(t *testing.T) {
	t.Parallel()
	f := newTransactionFixture(t)
	unknownAccount := mustTransaction(t, f.account.ID+1, ledger.NormalPurchase, 100, eventDate)
	valid := mustTransaction(t, f.account.ID, ledger.NormalPurchase, 100, eventDate)

	closedDB := newMigratedDatabase(t)
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}
	closed := postgres.NewTransactionRepository(closedDB)

	tests := []struct {
		name    string
		call    func() error
		wantErr error // nil when only a non-domain, wrapped error is expected
	}{
		{
			name:    "unknown account without key",
			call:    func() error { _, _, _, err := f.repo.Create(t.Context(), unknownAccount, nil, ""); return err },
			wantErr: ledger.ErrAccountNotFound,
		},
		{
			name: "unknown account with key",
			call: func() error {
				_, _, _, err := f.repo.Create(t.Context(), unknownAccount, mustKey(t, "k1"), unknownAccount.Fingerprint())
				return err
			},
			wantErr: ledger.ErrAccountNotFound,
		},
		{
			name: "key without fingerprint",
			call: func() error { _, _, _, err := f.repo.Create(t.Context(), valid, mustKey(t, "k2"), ""); return err },
		},
		{
			name: "closed database",
			call: func() error {
				_, _, _, err := closed.Create(t.Context(), valid, mustKey(t, "k3"), valid.Fingerprint())
				return err
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.call()
			if err == nil {
				t.Fatal("error = nil, want an error")
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want errors.Is %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && errors.Is(err, ledger.ErrAccountNotFound) {
				t.Errorf("error = %v, want an infrastructure error, not a domain one", err)
			}
			if err.Error() == errors.Unwrap(err).Error() {
				t.Errorf("error %q carries no context", err)
			}
		})
	}
}

func TestTransactionRepositoryRejectsACorruptStoredOperationType(t *testing.T) {
	t.Parallel()
	f := newTransactionFixture(t)
	mustExec(t, f.db, "INSERT INTO operation_types (id, description) VALUES (9, 'Unknown')")
	mustExec(t, f.db, `INSERT INTO transactions (account_id, operation_type_id, amount, event_date, idempotency_key, request_fingerprint)
		VALUES (?, 9, 100, now(), 'corrupt', repeat('a', 64))`, f.account.ID)
	tx := mustTransaction(t, f.account.ID, ledger.NormalPurchase, 100, eventDate)

	_, _, _, err := f.repo.Create(t.Context(), tx, mustKey(t, "corrupt"), tx.Fingerprint())
	if err == nil || errors.Is(err, ledger.ErrUnknownOperationType) {
		t.Errorf("Create() error = %v, want a storage error that is not the client-input sentinel", err)
	}
}
