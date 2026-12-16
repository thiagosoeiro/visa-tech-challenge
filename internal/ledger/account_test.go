package ledger_test

import (
	"errors"
	"math"
	"testing"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

func TestParseDocumentNumber(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{name: "11 digits", input: "12345678900"},
		{name: "14 digits", input: "12345678000195"},
		{name: "leading zeros", input: "00000000000"},
		{name: "empty", input: "", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "10 digits", input: "1234567890", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "12 digits", input: "123456789001", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "13 digits", input: "1234567890012", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "15 digits", input: "123456780001950", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "letters", input: "1234567890a", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "punctuation", input: "123.456.789-00", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "punctuation with 11 characters", input: "123456789-0", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "inner space", input: "12345 678900", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "surrounding spaces", input: " 12345678900 ", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "space with 11 characters", input: "1234567890 ", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "arabic-indic digits", input: "١٢٣٤٥٦٧٨٩٠٠", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "fullwidth digits", input: "１２３４５６７８９００", wantErr: ledger.ErrInvalidDocumentNumber},
		{name: "sign", input: "+1234567890", wantErr: ledger.ErrInvalidDocumentNumber},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ledger.ParseDocumentNumber(tt.input)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ParseDocumentNumber(%q) error = %v, want %v", tt.input, err, tt.wantErr)
			}
			want := tt.input
			if tt.wantErr != nil {
				want = ""
			}
			if got.String() != want {
				t.Errorf("ParseDocumentNumber(%q) = %q, want %q", tt.input, got.String(), want)
			}
		})
	}
}

func TestAccountErrorsAreDistinctSentinels(t *testing.T) {
	t.Parallel()
	sentinels := []error{
		ledger.ErrInvalidDocumentNumber, ledger.ErrAccountNotFound, ledger.ErrDocumentNumberTaken,
		ledger.ErrInsufficientBalance, ledger.ErrBalanceOutOfRange,
	}
	for i, err := range sentinels {
		wrapped := errors.Join(errors.New("adapter context"), err)
		for j, other := range sentinels {
			if got := errors.Is(wrapped, other); got != (i == j) {
				t.Errorf("errors.Is(wrapped %v, %v) = %v, want %v", err, other, got, i == j)
			}
		}
	}
}

func TestAccountKeepsItsDocumentNumber(t *testing.T) {
	t.Parallel()
	doc, err := ledger.ParseDocumentNumber("12345678900")
	if err != nil {
		t.Fatalf("ParseDocumentNumber: %v", err)
	}
	account := ledger.Account{ID: 1, DocumentNumber: doc}
	if account.DocumentNumber != doc || account.DocumentNumber.String() != "12345678900" {
		t.Errorf("Account.DocumentNumber = %q, want %q", account.DocumentNumber.String(), "12345678900")
	}
}

func TestAccountApply(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		balance     ledger.Amount
		amount      ledger.Amount // signed, as recorded on a transaction
		wantBalance ledger.Amount
		wantErr     error
	}{
		{name: "credit on an empty account", balance: 0, amount: 12345, wantBalance: 12345},
		{name: "credit adds to the balance", balance: 100, amount: 50, wantBalance: 150},
		{name: "debit within the balance", balance: 10000, amount: -2550, wantBalance: 7450},
		{name: "debit takes the balance to exactly zero", balance: 5000, amount: -5000, wantBalance: 0},
		{name: "debit one cent above the balance", balance: 5000, amount: -5001, wantErr: ledger.ErrInsufficientBalance},
		{name: "debit on an empty account", balance: 0, amount: -1, wantErr: ledger.ErrInsufficientBalance},
		{name: "largest debit int64 holds", balance: 0, amount: math.MinInt64 + 1, wantErr: ledger.ErrInsufficientBalance},
		{name: "credit up to the largest balance", balance: math.MaxInt64 - 1, amount: 1, wantBalance: math.MaxInt64},
		{name: "credit beyond the largest balance", balance: math.MaxInt64, amount: 1, wantErr: ledger.ErrBalanceOutOfRange},
		{name: "largest credit on a funded account", balance: 1, amount: math.MaxInt64, wantErr: ledger.ErrBalanceOutOfRange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			account := ledger.Account{ID: 1, Balance: tt.balance}

			got, err := account.Apply(tt.amount)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Apply(%d) on balance %d error = %v, want %v", tt.amount, tt.balance, err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if got.Balance != tt.wantBalance || got.ID != account.ID {
				t.Errorf("Apply(%d) on balance %d = %+v, want balance %d on account %d", tt.amount, tt.balance, got, tt.wantBalance, account.ID)
			}
		})
	}
}
