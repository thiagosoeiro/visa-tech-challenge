package ledger_test

import (
	"errors"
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
	sentinels := []error{ledger.ErrInvalidDocumentNumber, ledger.ErrAccountNotFound, ledger.ErrDocumentNumberTaken}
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
