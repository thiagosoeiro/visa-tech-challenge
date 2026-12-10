package ledger_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

var (
	errStorage = errors.New("storage unavailable")
	fixedNow   = time.Date(2026, 12, 9, 7, 30, 0, 0, time.FixedZone("UTC-3", -3*60*60))
)

// fakeAccounts is an in-memory ledger.AccountRepository.
type fakeAccounts struct {
	byID map[int64]ledger.Account
	err  error
}

func newFakeAccounts() *fakeAccounts {
	return &fakeAccounts{byID: map[int64]ledger.Account{}}
}

func (f *fakeAccounts) Create(_ context.Context, document ledger.DocumentNumber) (ledger.Account, error) {
	if f.err != nil {
		return ledger.Account{}, f.err
	}
	for _, a := range f.byID {
		if a.DocumentNumber == document {
			return ledger.Account{}, ledger.ErrDocumentNumberTaken
		}
	}
	a := ledger.Account{ID: int64(len(f.byID) + 1), DocumentNumber: document}
	f.byID[a.ID] = a
	return a, nil
}

func (f *fakeAccounts) FindByID(_ context.Context, id int64) (ledger.Account, error) {
	if f.err != nil {
		return ledger.Account{}, f.err
	}
	a, ok := f.byID[id]
	if !ok {
		return ledger.Account{}, ledger.ErrAccountNotFound
	}
	return a, nil
}

// storedTransaction is a transaction with the fingerprint it was stored with.
type storedTransaction struct {
	tx          ledger.Transaction
	fingerprint string
}

// fakeTransactions is an in-memory ledger.TransactionRepository that mirrors
// the contract of the postgres one: a known key returns the stored row.
type fakeTransactions struct {
	accounts *fakeAccounts
	all      []ledger.Transaction
	byKey    map[string]storedTransaction
	lastFP   string // fingerprint passed to the last Create
	err      error
}

func newFakeTransactions(accounts *fakeAccounts) *fakeTransactions {
	return &fakeTransactions{accounts: accounts, byKey: map[string]storedTransaction{}}
}

func (f *fakeTransactions) Create(
	_ context.Context, tx ledger.Transaction, key *ledger.IdempotencyKey, fingerprint string,
) (ledger.Transaction, bool, string, error) {
	f.lastFP = fingerprint
	if f.err != nil {
		return ledger.Transaction{}, false, "", f.err
	}
	if key != nil {
		if s, ok := f.byKey[key.String()]; ok {
			return s.tx, true, s.fingerprint, nil
		}
	}
	if _, ok := f.accounts.byID[tx.AccountID]; !ok {
		return ledger.Transaction{}, false, "", ledger.ErrAccountNotFound
	}
	tx.ID = int64(len(f.all) + 1)
	f.all = append(f.all, tx)
	if key != nil {
		f.byKey[key.String()] = storedTransaction{tx: tx, fingerprint: fingerprint}
	}
	return tx, false, fingerprint, nil
}

// newTestService returns a service on empty fakes, with one account (id 1)
// already stored and the clock fixed at fixedNow.
func newTestService(t *testing.T) (*ledger.Service, *fakeAccounts, *fakeTransactions) {
	t.Helper()
	accounts := newFakeAccounts()
	transactions := newFakeTransactions(accounts)
	service := ledger.NewService(accounts, transactions, func() time.Time { return fixedNow })
	if _, err := service.CreateAccount(t.Context(), "12345678900"); err != nil {
		t.Fatalf("setup account: %v", err)
	}
	return service, accounts, transactions
}

func mustKey(t *testing.T, text string) *ledger.IdempotencyKey {
	t.Helper()
	key, err := ledger.ParseIdempotencyKey(text)
	if err != nil {
		t.Fatalf("ParseIdempotencyKey(%q) error = %v", text, err)
	}
	return &key
}

func TestServiceCreateAccount(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		document string
		repoErr  error
		wantID   int64
		wantErr  error
	}{
		{name: "individual document", document: "98765432100", wantID: 2},
		{name: "company document", document: "12345678000195", wantID: 2},
		{name: "duplicate document", document: "12345678900", wantErr: ledger.ErrDocumentNumberTaken},
		{name: "invalid document", document: "123", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "repository error", document: "98765432100", repoErr: errStorage, wantErr: errStorage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			service, accounts, _ := newTestService(t)
			accounts.err = tt.repoErr

			got, err := service.CreateAccount(t.Context(), tt.document)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("CreateAccount() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if got.ID != tt.wantID || got.DocumentNumber.String() != tt.document {
				t.Errorf("CreateAccount() = %+v, want id %d and document %s", got, tt.wantID, tt.document)
			}
		})
	}
}

func TestServiceGetAccount(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		id      int64
		repoErr error
		wantErr error
	}{
		{name: "existing account", id: 1},
		{name: "unknown account", id: 99, wantErr: ledger.ErrAccountNotFound},
		{name: "repository error", id: 1, repoErr: errStorage, wantErr: errStorage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			service, accounts, _ := newTestService(t)
			accounts.err = tt.repoErr

			got, err := service.GetAccount(t.Context(), tt.id)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("GetAccount() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && (got.ID != tt.id || got.DocumentNumber.String() != "12345678900") {
				t.Errorf("GetAccount() = %+v, want account %d", got, tt.id)
			}
		})
	}
}

func TestServiceCreateTransaction(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		cmd        ledger.CreateTransactionCommand
		repoErr    error
		wantAmount ledger.Amount
		wantErr    error
	}{
		{name: "normal purchase is negative", cmd: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 1, Amount: "50"}, wantAmount: -5000},
		{name: "purchase with installments is negative", cmd: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 2, Amount: "23.5"}, wantAmount: -2350},
		{name: "withdrawal is negative", cmd: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 3, Amount: "18.7"}, wantAmount: -1870},
		{name: "credit voucher is positive", cmd: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 4, Amount: "60.00"}, wantAmount: 6000},
		{name: "unknown account", cmd: ledger.CreateTransactionCommand{AccountID: 99, OperationTypeID: 1, Amount: "1"}, wantErr: ledger.ErrAccountNotFound},
		{name: "invalid account id", cmd: ledger.CreateTransactionCommand{AccountID: 0, OperationTypeID: 1, Amount: "1"}, wantErr: ledger.ErrInvalidAccountID},
		{name: "unknown operation type", cmd: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 5, Amount: "1"}, wantErr: ledger.ErrUnknownOperationType},
		{name: "zero amount", cmd: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 1, Amount: "0"}, wantErr: ledger.ErrAmountNotPositive},
		{name: "negative amount", cmd: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 4, Amount: "-1"}, wantErr: ledger.ErrAmountNotPositive},
		{name: "malformed amount", cmd: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 1, Amount: "1e3"}, wantErr: ledger.ErrAmountMalformed},
		{name: "repository error", cmd: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 1, Amount: "1"}, repoErr: errStorage, wantErr: errStorage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			service, _, transactions := newTestService(t)
			transactions.err = tt.repoErr

			got, err := service.CreateTransaction(t.Context(), tt.cmd, nil)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("CreateTransaction() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if len(transactions.all) != 0 {
					t.Errorf("stored %d transactions on error, want none", len(transactions.all))
				}
				return
			}
			want := ledger.CreateTransactionResult{Transaction: ledger.Transaction{
				ID:            1,
				AccountID:     tt.cmd.AccountID,
				OperationType: ledger.OperationType(tt.cmd.OperationTypeID),
				Amount:        tt.wantAmount,
				EventDate:     fixedNow.UTC(),
			}}
			if got != want {
				t.Errorf("CreateTransaction() = %+v, want %+v", got, want)
			}
			if got.Transaction.EventDate.Location() != time.UTC {
				t.Errorf("event date location = %v, want UTC", got.Transaction.EventDate.Location())
			}
		})
	}
}

func TestServiceCreateTransactionIdempotency(t *testing.T) {
	t.Parallel()
	first := ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 1, Amount: "50.00"}
	tests := []struct {
		name         string
		retry        ledger.CreateTransactionCommand
		retryKey     string
		wantReplayed bool
		wantStored   int
		wantErr      error
	}{
		{name: "same key and content replays the original", retry: first, retryKey: "key-1", wantReplayed: true, wantStored: 1},
		{name: "same key and same amount in another spelling replays", retry: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 1, Amount: "50"}, retryKey: "key-1", wantReplayed: true, wantStored: 1},
		{name: "same key with different amount is rejected", retry: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 1, Amount: "50.01"}, retryKey: "key-1", wantErr: ledger.ErrIdempotencyKeyReused, wantStored: 1},
		{name: "same key with different operation type is rejected", retry: ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 4, Amount: "50.00"}, retryKey: "key-1", wantErr: ledger.ErrIdempotencyKeyReused, wantStored: 1},
		{name: "another key stores a new transaction", retry: first, retryKey: "key-2", wantStored: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			service, _, transactions := newTestService(t)
			original, err := service.CreateTransaction(t.Context(), first, mustKey(t, "key-1"))
			if err != nil || original.Replayed {
				t.Fatalf("first CreateTransaction() = %+v, %v; want a new transaction", original, err)
			}
			if fp := transactions.byKey["key-1"].fingerprint; fp != original.Transaction.Fingerprint() {
				t.Fatalf("stored fingerprint = %q, want %q", fp, original.Transaction.Fingerprint())
			}

			got, err := service.CreateTransaction(t.Context(), tt.retry, mustKey(t, tt.retryKey))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("retry CreateTransaction() error = %v, want %v", err, tt.wantErr)
			}
			if len(transactions.all) != tt.wantStored {
				t.Errorf("stored %d transactions, want %d", len(transactions.all), tt.wantStored)
			}
			if tt.wantErr != nil {
				if got != (ledger.CreateTransactionResult{}) {
					t.Errorf("retry CreateTransaction() = %+v on error, want zero value", got)
				}
				return
			}
			if got.Replayed != tt.wantReplayed {
				t.Errorf("Replayed = %v, want %v", got.Replayed, tt.wantReplayed)
			}
			if tt.wantReplayed && got.Transaction != original.Transaction {
				t.Errorf("replay = %+v, want the original %+v", got.Transaction, original.Transaction)
			}
		})
	}
}

func TestServiceCreateTransactionWithoutKeyStoresNoFingerprint(t *testing.T) {
	t.Parallel()
	service, _, transactions := newTestService(t)
	cmd := ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 1, Amount: "1"}
	for range 2 {
		got, err := service.CreateTransaction(t.Context(), cmd, nil)
		if err != nil || got.Replayed {
			t.Fatalf("CreateTransaction() = %+v, %v; want a new transaction", got, err)
		}
		if transactions.lastFP != "" {
			t.Errorf("fingerprint = %q without a key, want none", transactions.lastFP)
		}
	}
	if len(transactions.all) != 2 || len(transactions.byKey) != 0 {
		t.Errorf("stored %d transactions and %d keys, want 2 and 0", len(transactions.all), len(transactions.byKey))
	}
}
