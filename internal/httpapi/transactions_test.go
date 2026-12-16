package httpapi_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

const validTransactionBody = `{"account_id": 1, "operation_type_id": 4, "amount": 123.45}`

func storedTransaction(amount ledger.Amount) ledger.CreateTransactionResult {
	return ledger.CreateTransactionResult{Transaction: ledger.Transaction{
		ID:            9,
		AccountID:     1,
		OperationType: 4,
		Amount:        amount,
		EventDate:     time.Date(2026, 12, 9, 10, 32, 7, 0, time.UTC),
	}}
}

func TestCreateTransaction(t *testing.T) {
	t.Parallel()
	stub := &stubLedger{result: storedTransaction(12345)}

	rec := serve(t, stub, newRequest(http.MethodPost, "/transactions", validTransactionBody))

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Location"); got != "/transactions/9" {
		t.Errorf("Location = %q, want /transactions/9", got)
	}
	if got := rec.Header().Get("Idempotent-Replayed"); got != "" {
		t.Errorf("Idempotent-Replayed = %q on a first request, want none", got)
	}
	want := `{"transaction_id":9,"account_id":1,"operation_type_id":4,"amount":123.45,"event_date":"2026-12-09T10:32:07Z"}`
	if got := rec.Body.String(); got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
	wantCmd := ledger.CreateTransactionCommand{AccountID: 1, OperationTypeID: 4, Amount: "123.45"}
	if stub.gotCommand != wantCmd {
		t.Errorf("service got %+v, want %+v", stub.gotCommand, wantCmd)
	}
	if stub.gotKey != nil {
		t.Errorf("service got key %v without the header, want nil", stub.gotKey)
	}
}

func TestCreateTransactionRendersAmountWithTwoDecimals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		amount ledger.Amount
		want   string
	}{
		{12345, `"amount":123.45,`},
		{-5000, `"amount":-50.00,`},
		{-5, `"amount":-0.05,`},
		{100, `"amount":1.00,`},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			rec := serve(t, &stubLedger{result: storedTransaction(tt.amount)},
				newRequest(http.MethodPost, "/transactions", validTransactionBody))

			if !strings.Contains(rec.Body.String(), tt.want) {
				t.Errorf("body = %s, want it to contain %s", rec.Body, tt.want)
			}
		})
	}
}

func TestCreateTransactionPassesAmountTextVerbatim(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		want string
	}{
		{"trailing zero", `{"account_id": 1, "operation_type_id": 4, "amount": 10.50}`, "10.50"},
		{"too many decimals", `{"account_id": 1, "operation_type_id": 4, "amount": 10.505}`, "10.505"},
		{"exponent", `{"account_id": 1, "operation_type_id": 4, "amount": 1e2}`, "1e2"},
		{"beyond float64 precision", `{"account_id": 1, "operation_type_id": 4, "amount": 90071992547409.93}`, "90071992547409.93"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubLedger{result: storedTransaction(1)}

			serve(t, stub, newRequest(http.MethodPost, "/transactions", tt.body))

			if stub.gotCommand.Amount != tt.want {
				t.Errorf("service got amount %q, want %q", stub.gotCommand.Amount, tt.want)
			}
		})
	}
}

func TestCreateTransactionWithIdempotencyKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		replayed     bool
		wantReplayed string
	}{
		{"first request", false, ""},
		{"replay", true, "true"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := storedTransaction(-5000)
			result.Replayed = tt.replayed
			stub := &stubLedger{result: result}
			req := newRequest(http.MethodPost, "/transactions", validTransactionBody)
			req.Header.Set("Idempotency-Key", "order-42")

			rec := serve(t, stub, req)

			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, want 201; body %s", rec.Code, rec.Body)
			}
			if got := rec.Header().Get("Idempotent-Replayed"); got != tt.wantReplayed {
				t.Errorf("Idempotent-Replayed = %q, want %q", got, tt.wantReplayed)
			}
			if stub.gotKey == nil || stub.gotKey.String() != "order-42" {
				t.Errorf("service got key %v, want order-42", stub.gotKey)
			}
		})
	}
}

func TestCreateTransactionFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		body       string
		keys       []string // Idempotency-Key header values; nil sends none
		serviceErr error
		wantStatus int
		wantDetail string
	}{
		// Rejected by the transport before the service is called.
		{"amount as a JSON string", `{"account_id": 1, "operation_type_id": 4, "amount": "123.45"}`, nil, nil, http.StatusUnprocessableEntity, "invalid amount"},
		{"missing amount", `{"account_id": 1, "operation_type_id": 4}`, nil, nil, http.StatusUnprocessableEntity, "invalid amount"},
		{"amount as an object", `{"account_id": 1, "operation_type_id": 4, "amount": {}}`, nil, nil, http.StatusUnprocessableEntity, "invalid amount"},
		{"account id as a JSON string", `{"account_id": "1", "operation_type_id": 4, "amount": 1}`, nil, nil, http.StatusUnprocessableEntity, "account_id"},
		{"fractional operation type id", `{"account_id": 1, "operation_type_id": 4.5, "amount": 1}`, nil, nil, http.StatusUnprocessableEntity, "operation_type_id"},
		{"malformed JSON", `{"account_id": 1,`, nil, nil, http.StatusBadRequest, "malformed"},
		{"JSON number instead of an object", `5`, nil, nil, http.StatusBadRequest, "JSON object"},
		{"unknown field", `{"account_id": 1, "operation_type_id": 4, "amount": 1, "event_date": "2026-01-01"}`, nil, nil, http.StatusBadRequest, "unknown field"},
		{"oversized body", `{"account_id": 1, "operation_type_id": 4, "amount": 1` + strings.Repeat(" ", 1<<20) + `}`, nil, nil, http.StatusRequestEntityTooLarge, "1048576 bytes"},
		{"empty idempotency key", validTransactionBody, []string{""}, nil, http.StatusUnprocessableEntity, "invalid idempotency key"},
		{"idempotency key too long", validTransactionBody, []string{strings.Repeat("k", 256)}, nil, http.StatusUnprocessableEntity, "invalid idempotency key"},
		{"idempotency key not visible ASCII", validTransactionBody, []string{"chave ção"}, nil, http.StatusUnprocessableEntity, "invalid idempotency key"},
		{"two idempotency keys", validTransactionBody, []string{"a", "b"}, nil, http.StatusUnprocessableEntity, "invalid idempotency key"},
		// Rejected by the ledger.
		{"zero amount", validTransactionBody, nil, ledger.ErrAmountNotPositive, http.StatusUnprocessableEntity, "greater than zero"},
		{"too many decimals", validTransactionBody, nil, ledger.ErrAmountTooPrecise, http.StatusUnprocessableEntity, "decimal places"},
		{"exponent amount", validTransactionBody, nil, ledger.ErrAmountMalformed, http.StatusUnprocessableEntity, "decimal number"},
		{"amount too large", validTransactionBody, nil, ledger.ErrAmountOutOfRange, http.StatusUnprocessableEntity, "too large"},
		{"unknown operation type", validTransactionBody, nil, ledger.ErrUnknownOperationType, http.StatusUnprocessableEntity, "unknown operation type"},
		{"non-positive account id", validTransactionBody, nil, ledger.ErrInvalidAccountID, http.StatusUnprocessableEntity, "invalid account id"},
		{"unknown account", validTransactionBody, nil, ledger.ErrAccountNotFound, http.StatusUnprocessableEntity, "account not found"},
		{"idempotency key reused", validTransactionBody, []string{"order-42"}, ledger.ErrIdempotencyKeyReused, http.StatusUnprocessableEntity, "different request"},
		{"debit above the balance", validTransactionBody, nil, ledger.ErrInsufficientBalance, http.StatusUnprocessableEntity, "insufficient balance"},
		{"credit beyond the largest balance", validTransactionBody, nil, ledger.ErrBalanceOutOfRange, http.StatusUnprocessableEntity, "balance out of range"},
		{"unexpected error", validTransactionBody, nil, errors.New("deadlock detected"), http.StatusInternalServerError, "unexpected error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubLedger{err: tt.serviceErr}
			req := newRequest(http.MethodPost, "/transactions", tt.body)
			for _, key := range tt.keys {
				req.Header.Add("Idempotency-Key", key)
			}

			rec := serve(t, stub, req)

			assertProblem(t, rec, tt.wantStatus, tt.wantDetail)
			if tt.serviceErr == nil && stub.called {
				t.Error("service was called for a request the transport should reject")
			}
		})
	}
}
