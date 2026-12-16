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

// fund records a keyless credit voucher of cents on the fixture's account, so
// debit operations have a balance to draw from.
func (f transactionFixture) fund(t *testing.T, cents ledger.Amount) {
	t.Helper()
	credit := mustTransaction(t, f.account.ID, ledger.CreditVoucher, cents, eventDate)
	if _, _, _, err := f.repo.Create(t.Context(), credit, nil, ""); err != nil {
		t.Fatalf("fund account with %d: %v", cents, err)
	}
}

// balance reads the fixture's account balance through the account repository.
func (f transactionFixture) balance(t *testing.T) ledger.Amount {
	t.Helper()
	account, err := postgres.NewAccountRepository(f.db).FindByID(t.Context(), f.account.ID)
	if err != nil {
		t.Fatalf("FindByID(%d) error = %v", f.account.ID, err)
	}
	return account.Balance
}

// keyedRows counts the stored transactions carrying key.
func (f transactionFixture) keyedRows(t *testing.T, key string) int {
	t.Helper()
	var rows int
	if err := f.db.NewSelect().Table("transactions").ColumnExpr("count(*)").Where("idempotency_key = ?", key).Scan(t.Context(), &rows); err != nil {
		t.Fatalf("count rows with key %q: %v", key, err)
	}
	return rows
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
	f.fund(t, 2*5075)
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
	f.fund(t, 12345)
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
			f.fund(t, 999999)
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
	f.fund(t, 100)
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

	if rows := f.keyedRows(t, key.String()); rows != 1 {
		t.Errorf("%d rows stored, want 1", rows)
	}
	if got := f.balance(t); got != 0 {
		t.Errorf("balance = %d, want 0: the debit applied once", got)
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

func TestTransactionRepositoryCreateAppliesTheAmountToTheBalance(t *testing.T) {
	t.Parallel()
	f := newTransactionFixture(t)
	f.fund(t, 10000)
	debit := mustTransaction(t, f.account.ID, ledger.NormalPurchase, 2550, eventDate)
	key := mustKey(t, "debit-once")

	for range 2 { // the second call is a replay
		if _, _, _, err := f.repo.Create(t.Context(), debit, key, debit.Fingerprint()); err != nil {
			t.Fatalf("Create() error = %v", err)
		}
	}

	if got := f.balance(t); got != 7450 {
		t.Errorf("balance = %d, want 7450: credit 10000, one debit of 2550, the replay changes nothing", got)
	}
}

func TestTransactionRepositoryDebitAboveTheBalanceStoresNothing(t *testing.T) {
	t.Parallel()
	f := newTransactionFixture(t)
	f.fund(t, 1000)
	key := mustKey(t, "too-much")
	tooMuch := mustTransaction(t, f.account.ID, ledger.Withdrawal, 1001, eventDate)

	_, _, _, err := f.repo.Create(t.Context(), tooMuch, key, tooMuch.Fingerprint())

	if !errors.Is(err, ledger.ErrInsufficientBalance) {
		t.Fatalf("Create() error = %v, want %v", err, ledger.ErrInsufficientBalance)
	}
	if got := f.balance(t); got != 1000 {
		t.Errorf("balance = %d, want 1000 untouched", got)
	}
	if rows := f.keyedRows(t, key.String()); rows != 0 {
		t.Errorf("%d rows stored with the refused key, want 0", rows)
	}

	// The refused request stored nothing, so its key is free for a new one.
	fits := mustTransaction(t, f.account.ID, ledger.Withdrawal, 1000, eventDate)
	if _, replayed, _, err := f.repo.Create(t.Context(), fits, key, fits.Fingerprint()); err != nil || replayed {
		t.Fatalf("Create() with the freed key: replayed %v, error %v; want a new transaction", replayed, err)
	}
	if got := f.balance(t); got != 0 {
		t.Errorf("balance = %d, want 0", got)
	}
}

func TestTransactionRepositoryConcurrentDebitsNeverOverdraw(t *testing.T) {
	t.Parallel()
	f := newTransactionFixture(t)
	f.fund(t, 10000)
	debit := mustTransaction(t, f.account.ID, ledger.NormalPurchase, 1000, eventDate)

	const callers = 50
	errs := make([]error, callers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			<-start
			_, _, _, errs[i] = f.repo.Create(t.Context(), debit, nil, "")
		})
	}
	close(start)
	wg.Wait()

	succeeded := 0
	for i, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case !errors.Is(err, ledger.ErrInsufficientBalance):
			t.Errorf("caller %d: Create() error = %v, want nil or %v", i, err, ledger.ErrInsufficientBalance)
		}
	}
	if succeeded != 10 {
		t.Errorf("%d debits of 1000 succeeded on a balance of 10000, want exactly 10", succeeded)
	}

	var recorded ledger.Amount
	if err := f.db.NewSelect().Table("transactions").ColumnExpr("sum(amount)").Where("account_id = ?", f.account.ID).Scan(t.Context(), &recorded); err != nil {
		t.Fatalf("sum amounts: %v", err)
	}
	if got := f.balance(t); got != 0 || got != recorded {
		t.Errorf("balance = %d, sum of recorded amounts = %d; want both 0", got, recorded)
	}
}
