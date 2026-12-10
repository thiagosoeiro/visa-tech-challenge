package ledger_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

func TestParseIdempotencyKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{name: "1 character", input: "a"},
		{name: "uuid", input: "3f8a2c1e-7b4d-4e9a-9c3f-1a2b3c4d5e6f"},
		{name: "every visible ASCII character", input: visibleASCII()},
		{name: "255 characters", input: strings.Repeat("k", 255)},
		{name: "empty", input: "", wantErr: ledger.ErrInvalidIdempotencyKey},
		{name: "256 characters", input: strings.Repeat("k", 256), wantErr: ledger.ErrInvalidIdempotencyKey},
		{name: "space", input: "key 1", wantErr: ledger.ErrInvalidIdempotencyKey},
		{name: "only a space", input: " ", wantErr: ledger.ErrInvalidIdempotencyKey},
		{name: "tab", input: "key\t1", wantErr: ledger.ErrInvalidIdempotencyKey},
		{name: "newline", input: "key\n", wantErr: ledger.ErrInvalidIdempotencyKey},
		{name: "NUL", input: "key\x00", wantErr: ledger.ErrInvalidIdempotencyKey},
		{name: "DEL", input: "key\x7f", wantErr: ledger.ErrInvalidIdempotencyKey},
		{name: "non-ASCII", input: "chave-ção", wantErr: ledger.ErrInvalidIdempotencyKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ledger.ParseIdempotencyKey(tt.input)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ParseIdempotencyKey(%q) error = %v, want %v", tt.input, err, tt.wantErr)
			}
			want := tt.input
			if tt.wantErr != nil {
				want = ""
			}
			if got.String() != want {
				t.Errorf("ParseIdempotencyKey(%q).String() = %q, want %q", tt.input, got.String(), want)
			}
		})
	}
}

func TestIdempotencyErrorsAreDistinct(t *testing.T) {
	t.Parallel()
	if errors.Is(ledger.ErrIdempotencyKeyReused, ledger.ErrInvalidIdempotencyKey) ||
		errors.Is(ledger.ErrInvalidIdempotencyKey, ledger.ErrIdempotencyKeyReused) {
		t.Error("ErrIdempotencyKeyReused and ErrInvalidIdempotencyKey must not match each other")
	}
}

func visibleASCII() string {
	var b strings.Builder
	for c := byte(0x21); c <= 0x7e; c++ {
		b.WriteByte(c)
	}
	return b.String()
}
