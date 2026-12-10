package ledger_test

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

func TestParseOperationType(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name            string
		id              int64
		want            ledger.OperationType
		wantDescription string
		wantErr         error
	}{
		{name: "normal purchase", id: 1, want: ledger.NormalPurchase, wantDescription: "Normal Purchase"},
		{name: "purchase with installments", id: 2, want: ledger.PurchaseWithInstallments, wantDescription: "Purchase with installments"},
		{name: "withdrawal", id: 3, want: ledger.Withdrawal, wantDescription: "Withdrawal"},
		{name: "credit voucher", id: 4, want: ledger.CreditVoucher, wantDescription: "Credit Voucher"},
		{name: "zero", id: 0, wantErr: ledger.ErrUnknownOperationType},
		{name: "next unused id", id: 5, wantErr: ledger.ErrUnknownOperationType},
		{name: "negative", id: -1, wantErr: ledger.ErrUnknownOperationType},
		{name: "min int64", id: math.MinInt64, wantErr: ledger.ErrUnknownOperationType},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ledger.ParseOperationType(tt.id)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ParseOperationType(%d) error = %v, want %v", tt.id, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("ParseOperationType(%d) = %d, want %d", tt.id, got, tt.want)
			}
			if got.Description() != tt.wantDescription {
				t.Errorf("Description() = %q, want %q", got.Description(), tt.wantDescription)
			}
		})
	}
}

func TestOperationTypeSignedAmount(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		opType ledger.OperationType
		amount ledger.Amount
		want   ledger.Amount
	}{
		{name: "normal purchase is a debit", opType: ledger.NormalPurchase, amount: 5000, want: -5000},
		{name: "purchase with installments is a debit", opType: ledger.PurchaseWithInstallments, amount: 2345, want: -2345},
		{name: "withdrawal is a debit", opType: ledger.Withdrawal, amount: 1, want: -1},
		{name: "credit voucher is a credit", opType: ledger.CreditVoucher, amount: 6000, want: 6000},
		{name: "largest debit fits in int64", opType: ledger.Withdrawal, amount: math.MaxInt64, want: -math.MaxInt64},
		{name: "largest credit", opType: ledger.CreditVoucher, amount: math.MaxInt64, want: math.MaxInt64},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.opType.SignedAmount(tt.amount); got != tt.want {
				t.Errorf("%s.SignedAmount(%d) = %d, want %d", tt.opType.Description(), tt.amount, got, tt.want)
			}
		})
	}
}

func TestOperationTypesListsEveryTypeInIDOrder(t *testing.T) {
	t.Parallel()
	want := []ledger.OperationType{
		ledger.NormalPurchase,
		ledger.PurchaseWithInstallments,
		ledger.Withdrawal,
		ledger.CreditVoucher,
	}
	got := ledger.OperationTypes()
	if !slices.Equal(got, want) {
		t.Fatalf("OperationTypes() = %v, want %v", got, want)
	}

	got[0] = ledger.CreditVoucher
	if ledger.OperationTypes()[0] != ledger.NormalPurchase {
		t.Error("OperationTypes() exposes its internal table to callers")
	}
}
