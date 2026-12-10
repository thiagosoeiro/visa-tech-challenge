package ledger_test

import (
	"errors"
	"testing"
	"time"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

func TestNewTransaction(t *testing.T) {
	t.Parallel()
	saoPaulo := time.FixedZone("UTC-3", -3*60*60)
	eventDate := time.Date(2026, 12, 9, 10, 30, 0, 0, saoPaulo)

	tests := []struct {
		name       string
		accountID  int64
		opType     ledger.OperationType
		amount     ledger.Amount
		wantAmount ledger.Amount
		wantErr    error
	}{
		{name: "normal purchase is negative", accountID: 1, opType: ledger.NormalPurchase, amount: 5000, wantAmount: -5000},
		{name: "purchase with installments is negative", accountID: 1, opType: ledger.PurchaseWithInstallments, amount: 2345, wantAmount: -2345},
		{name: "withdrawal is negative", accountID: 1, opType: ledger.Withdrawal, amount: 1, wantAmount: -1},
		{name: "credit voucher is positive", accountID: 1, opType: ledger.CreditVoucher, amount: 6000, wantAmount: 6000},
		{name: "zero account id", accountID: 0, opType: ledger.NormalPurchase, amount: 100, wantErr: ledger.ErrInvalidAccountID},
		{name: "negative account id", accountID: -1, opType: ledger.NormalPurchase, amount: 100, wantErr: ledger.ErrInvalidAccountID},
		{name: "unknown operation type", accountID: 1, opType: 5, amount: 100, wantErr: ledger.ErrUnknownOperationType},
		{name: "zero amount", accountID: 1, opType: ledger.NormalPurchase, amount: 0, wantErr: ledger.ErrAmountNotPositive},
		{name: "negative amount", accountID: 1, opType: ledger.CreditVoucher, amount: -100, wantErr: ledger.ErrAmountNotPositive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ledger.NewTransaction(tt.accountID, tt.opType, tt.amount, eventDate)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("NewTransaction() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if got != (ledger.Transaction{}) {
					t.Errorf("NewTransaction() = %+v on error, want zero value", got)
				}
				return
			}
			want := ledger.Transaction{
				AccountID:     tt.accountID,
				OperationType: tt.opType,
				Amount:        tt.wantAmount,
				EventDate:     eventDate.UTC(),
			}
			if got != want {
				t.Errorf("NewTransaction() = %+v, want %+v", got, want)
			}
		})
	}
}

func TestNewTransactionNormalizesEventDateToUTC(t *testing.T) {
	t.Parallel()
	local := time.Date(2026, 12, 9, 21, 0, 0, 0, time.FixedZone("UTC-3", -3*60*60))

	got, err := ledger.NewTransaction(1, ledger.NormalPurchase, 100, local)
	if err != nil {
		t.Fatalf("NewTransaction() error = %v", err)
	}
	if got.EventDate.Location() != time.UTC {
		t.Errorf("EventDate location = %v, want UTC", got.EventDate.Location())
	}
	if want := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC); !got.EventDate.Equal(want) || got.EventDate != want {
		t.Errorf("EventDate = %v, want %v", got.EventDate, want)
	}
}

func TestTransactionFingerprint(t *testing.T) {
	t.Parallel()
	eventDate := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	mustTransaction := func(accountID int64, opType ledger.OperationType, amount ledger.Amount) ledger.Transaction {
		t.Helper()
		tx, err := ledger.NewTransaction(accountID, opType, amount, eventDate)
		if err != nil {
			t.Fatalf("NewTransaction() error = %v", err)
		}
		return tx
	}
	base := mustTransaction(1, ledger.NormalPurchase, 12345)

	t.Run("deterministic and SHA-256 hex", func(t *testing.T) {
		t.Parallel()
		again := mustTransaction(1, ledger.NormalPurchase, 12345)
		again.ID = 99
		again.EventDate = eventDate.Add(time.Hour)
		if base.Fingerprint() != again.Fingerprint() {
			t.Errorf("Fingerprint() differs for the same command: %s vs %s", base.Fingerprint(), again.Fingerprint())
		}
		// sha256("1:1:-12345"): pins the canonical form, which stored fingerprints depend on.
		if want := "7b206053572efddc726f5c49e2302fd334e0e17498bde610c686349a4b5c8f25"; base.Fingerprint() != want {
			t.Errorf("Fingerprint() = %q, want %q", base.Fingerprint(), want)
		}
	})

	tests := []struct {
		name  string
		other ledger.Transaction
	}{
		{name: "account id", other: mustTransaction(2, ledger.NormalPurchase, 12345)},
		{name: "operation type", other: mustTransaction(1, ledger.Withdrawal, 12345)},
		{name: "amount", other: mustTransaction(1, ledger.NormalPurchase, 12346)},
		{name: "fields that could run together", other: mustTransaction(11, ledger.NormalPurchase, 2345)},
	}
	for _, tt := range tests {
		t.Run("differs by "+tt.name, func(t *testing.T) {
			t.Parallel()
			if base.Fingerprint() == tt.other.Fingerprint() {
				t.Errorf("Fingerprint() equal for %+v and %+v", base, tt.other)
			}
		})
	}
}
