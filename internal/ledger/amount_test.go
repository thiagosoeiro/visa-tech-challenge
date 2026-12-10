package ledger_test

import (
	"errors"
	"math"
	"testing"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

func TestParseAmount(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		text    string
		want    ledger.Amount
		wantErr error
	}{
		{name: "two fraction digits", text: "123.45", want: 12345},
		{name: "whole number", text: "1", want: 100},
		{name: "one fraction digit", text: "1.5", want: 150},
		{name: "smallest amount", text: "0.01", want: 1},
		{name: "leading zeros", text: "007.10", want: 710},
		{name: "max int64 cents", text: "92233720368547758.07", want: math.MaxInt64},
		{name: "zero", text: "0", wantErr: ledger.ErrAmountNotPositive},
		{name: "zero with fraction", text: "0.00", wantErr: ledger.ErrAmountNotPositive},
		{name: "negative", text: "-1", wantErr: ledger.ErrAmountNotPositive},
		{name: "negative zero", text: "-0", wantErr: ledger.ErrAmountNotPositive},
		{name: "exponent notation", text: "1e2", wantErr: ledger.ErrAmountMalformed},
		{name: "upper case exponent", text: "1.5E2", wantErr: ledger.ErrAmountMalformed},
		{name: "three fraction digits", text: "1.234", wantErr: ledger.ErrAmountTooPrecise},
		{name: "trailing zero beyond cents", text: "10.500", wantErr: ledger.ErrAmountTooPrecise},
		{name: "missing whole part", text: ".5", wantErr: ledger.ErrAmountMalformed},
		{name: "missing fraction digits", text: "5.", wantErr: ledger.ErrAmountMalformed},
		{name: "empty", text: "", wantErr: ledger.ErrAmountMalformed},
		{name: "letters", text: "abc", wantErr: ledger.ErrAmountMalformed},
		{name: "explicit plus sign", text: "+1", wantErr: ledger.ErrAmountMalformed},
		{name: "surrounding spaces", text: " 1 ", wantErr: ledger.ErrAmountMalformed},
		{name: "two separators", text: "1.2.3", wantErr: ledger.ErrAmountMalformed},
		{name: "comma separator", text: "1,50", wantErr: ledger.ErrAmountMalformed},
		{name: "one cent over max int64", text: "92233720368547758.08", wantErr: ledger.ErrAmountOutOfRange},
		{name: "far beyond int64", text: "100000000000000000000", wantErr: ledger.ErrAmountOutOfRange},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ledger.ParseAmount(tt.text)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ParseAmount(%q) error = %v, want %v", tt.text, err, tt.wantErr)
				}
				if !errors.Is(err, ledger.ErrInvalidAmount) {
					t.Fatalf("ParseAmount(%q) error = %v, want it to wrap ErrInvalidAmount", tt.text, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseAmount(%q) unexpected error: %v", tt.text, err)
			}
			if got != tt.want {
				t.Fatalf("ParseAmount(%q) = %d cents, want %d", tt.text, got, tt.want)
			}
		})
	}
}

func TestAmountString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		amount ledger.Amount
		want   string
	}{
		{amount: 12345, want: "123.45"},
		{amount: 5, want: "0.05"},
		{amount: 0, want: "0.00"},
		{amount: -5000, want: "-50.00"},
		{amount: -1, want: "-0.01"},
		{amount: math.MaxInt64, want: "92233720368547758.07"},
		{amount: math.MinInt64, want: "-92233720368547758.08"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			if got := tt.amount.String(); got != tt.want {
				t.Fatalf("Amount(%d).String() = %q, want %q", int64(tt.amount), got, tt.want)
			}
		})
	}
}

func TestParseAmountRoundTripNormalizesToCents(t *testing.T) {
	t.Parallel()
	tests := []struct {
		text string
		want string
	}{
		{text: "123.45", want: "123.45"},
		{text: "1", want: "1.00"},
		{text: "1.5", want: "1.50"},
		{text: "0.01", want: "0.01"},
		{text: "007.1", want: "7.10"},
	}

	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			t.Parallel()
			amount, err := ledger.ParseAmount(tt.text)
			if err != nil {
				t.Fatalf("ParseAmount(%q) unexpected error: %v", tt.text, err)
			}
			if got := amount.String(); got != tt.want {
				t.Fatalf("ParseAmount(%q).String() = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}
