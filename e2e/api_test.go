//go:build e2e

// Package e2e drives the running stack over HTTP: the real API binary in
// its container, backed by PostgreSQL. `make e2e` starts that stack; the
// tests only need its base URL.
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	defaultBaseURL = "http://localhost:8080"
	readyTimeout   = 60 * time.Second
)

var (
	baseURL = defaultBaseURL
	client  = &http.Client{Timeout: 10 * time.Second}

	// runID makes document numbers and idempotency keys unique per run, so
	// the suite also passes against a stack that already holds data.
	runID       = time.Now().UnixNano()
	docSequence atomic.Int64
)

func TestMain(m *testing.M) {
	if url := os.Getenv("E2E_BASE_URL"); url != "" {
		baseURL = strings.TrimRight(url, "/")
	}
	if err := waitUntilReady(); err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// waitUntilReady polls the API until it answers any HTTP response: the
// container is up before the server listens, and the server only listens
// after the database is migrated.
func waitUntilReady() error {
	deadline := time.Now().Add(readyTimeout)
	for {
		resp, err := client.Get(baseURL + "/accounts/1")
		if err == nil {
			_ = resp.Body.Close() // only the answer matters here
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("API at %s not answering after %s: %w", baseURL, readyTimeout, err)
		}
		time.Sleep(time.Second)
	}
}

type account struct {
	AccountID      int64       `json:"account_id"`
	DocumentNumber string      `json:"document_number"`
	Balance        json.Number `json:"balance"`
}

type transaction struct {
	TransactionID   int64       `json:"transaction_id"`
	AccountID       int64       `json:"account_id"`
	OperationTypeID int64       `json:"operation_type_id"`
	Amount          json.Number `json:"amount"`
	EventDate       time.Time   `json:"event_date"`
}

type problem struct {
	Status int    `json:"status"`
	Detail string `json:"detail"`
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func TestAccounts(t *testing.T) {
	t.Parallel()
	doc := newDocumentNumber()

	created := post(t, "/accounts", fmt.Sprintf(`{"document_number":%q}`, doc), nil)
	requireStatus(t, created, http.StatusCreated)
	var acc account
	decode(t, created, &acc)
	if acc.AccountID <= 0 || acc.DocumentNumber != doc || acc.Balance != "0.00" {
		t.Fatalf("created account = %+v, want a positive id, document %s and balance 0.00", acc, doc)
	}
	if want := fmt.Sprintf("/accounts/%d", acc.AccountID); created.header.Get("Location") != want {
		t.Errorf("Location = %q, want %q", created.header.Get("Location"), want)
	}

	t.Run("get returns the created account", func(t *testing.T) {
		t.Parallel()
		got := get(t, fmt.Sprintf("/accounts/%d", acc.AccountID))
		requireStatus(t, got, http.StatusOK)
		var fetched account
		decode(t, got, &fetched)
		if fetched != acc {
			t.Errorf("fetched account = %+v, want %+v", fetched, acc)
		}
	})

	t.Run("duplicate document number is a conflict", func(t *testing.T) {
		t.Parallel()
		dup := post(t, "/accounts", fmt.Sprintf(`{"document_number":%q}`, doc), nil)
		requireProblem(t, dup, http.StatusConflict)
	})

	t.Run("unknown account is not found", func(t *testing.T) {
		t.Parallel()
		requireProblem(t, get(t, "/accounts/9223372036854775807"), http.StatusNotFound)
	})
}

func TestTransactionPerOperationType(t *testing.T) {
	t.Parallel()
	accountID := createAccount(t)
	fund(t, accountID, "200") // covers every debit below

	tests := []struct {
		name            string
		operationTypeID int64
		amount          string
		wantAmount      string
	}{
		{"normal purchase is negative", 1, "123.45", "-123.45"},
		{"purchase with installments is negative", 2, "10", "-10.00"},
		{"withdrawal is negative", 3, "0.5", "-0.50"},
		{"credit voucher is positive", 4, "60.1", "60.10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resp := post(t, "/transactions", transactionBody(accountID, tt.operationTypeID, tt.amount), nil)
			requireStatus(t, resp, http.StatusCreated)
			tx := decodeTransaction(t, resp)
			if tx.TransactionID <= 0 || tx.AccountID != accountID || tx.OperationTypeID != tt.operationTypeID {
				t.Errorf("transaction = %+v, want account %d and operation type %d", tx, accountID, tt.operationTypeID)
			}
			if tx.Amount.String() != tt.wantAmount {
				t.Errorf("amount = %s, want %s", tx.Amount, tt.wantAmount)
			}
			if tx.EventDate.IsZero() {
				t.Error("event_date is missing")
			}
		})
	}
}

func TestIdempotentTransaction(t *testing.T) {
	t.Parallel()
	accountID := createAccount(t)
	fund(t, accountID, "100")
	key := map[string]string{"Idempotency-Key": fmt.Sprintf("e2e-%d", runID)}
	body := transactionBody(accountID, 1, "50")

	first := post(t, "/transactions", body, key)
	requireStatus(t, first, http.StatusCreated)
	if got := first.header.Get("Idempotent-Replayed"); got != "" {
		t.Errorf("first request Idempotent-Replayed = %q, want no header", got)
	}

	t.Run("replay returns the same transaction", func(t *testing.T) {
		t.Parallel()
		replay := post(t, "/transactions", body, key)
		requireStatus(t, replay, http.StatusCreated)
		if got := replay.header.Get("Idempotent-Replayed"); got != "true" {
			t.Errorf("replay Idempotent-Replayed = %q, want true", got)
		}
		original, replayed := decodeTransaction(t, first), decodeTransaction(t, replay)
		if !original.EventDate.Equal(replayed.EventDate) {
			t.Errorf("replayed event_date = %s, want %s", replayed.EventDate, original.EventDate)
		}
		original.EventDate, replayed.EventDate = time.Time{}, time.Time{}
		if replayed != original {
			t.Errorf("replayed transaction = %+v, want %+v", replayed, original)
		}
	})

	t.Run("same key with different content is rejected", func(t *testing.T) {
		t.Parallel()
		resp := post(t, "/transactions", transactionBody(accountID, 1, "51"), key)
		requireProblem(t, resp, http.StatusUnprocessableEntity)
	})
}

func TestBalance(t *testing.T) {
	t.Parallel()
	accountID := createAccount(t)
	fund(t, accountID, "100")

	requireStatus(t, post(t, "/transactions", transactionBody(accountID, 1, "30.50"), nil), http.StatusCreated)
	requireBalance(t, accountID, "69.50")

	requireProblem(t, post(t, "/transactions", transactionBody(accountID, 3, "69.51"), nil), http.StatusUnprocessableEntity)
	requireBalance(t, accountID, "69.50")

	requireStatus(t, post(t, "/transactions", transactionBody(accountID, 3, "69.50"), nil), http.StatusCreated)
	requireBalance(t, accountID, "0.00")
}

func TestValidation(t *testing.T) {
	t.Parallel()
	accountID := createAccount(t)

	tests := []struct {
		name string
		path string
		body string
	}{
		{"document number with the wrong length", "/accounts", `{"document_number":"123"}`},
		{"document number with non-digits", "/accounts", `{"document_number":"1234567890a"}`},
		{"amount sent as a string", "/transactions", fmt.Sprintf(`{"account_id":%d,"operation_type_id":1,"amount":"10.00"}`, accountID)},
		{"negative amount", "/transactions", transactionBody(accountID, 1, "-10")},
		{"zero amount", "/transactions", transactionBody(accountID, 1, "0")},
		{"amount with more than two decimals", "/transactions", transactionBody(accountID, 1, "1.234")},
		{"unknown operation type", "/transactions", transactionBody(accountID, 5, "10")},
		{"unknown account", "/transactions", transactionBody(9223372036854775807, 1, "10")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			requireProblem(t, post(t, tt.path, tt.body, nil), http.StatusUnprocessableEntity)
		})
	}
}

// newDocumentNumber returns an 11-digit document number no earlier request
// of this or a previous run has used.
func newDocumentNumber() string {
	return fmt.Sprintf("%011d", (runID/1000+docSequence.Add(1))%100_000_000_000)
}

func createAccount(t *testing.T) int64 {
	t.Helper()
	resp := post(t, "/accounts", fmt.Sprintf(`{"document_number":%q}`, newDocumentNumber()), nil)
	requireStatus(t, resp, http.StatusCreated)
	var acc account
	decode(t, resp, &acc)
	return acc.AccountID
}

// fund records a credit voucher of amount on the account, so debit
// operations have a balance to draw from.
func fund(t *testing.T, accountID int64, amount string) {
	t.Helper()
	requireStatus(t, post(t, "/transactions", transactionBody(accountID, 4, amount), nil), http.StatusCreated)
}

func requireBalance(t *testing.T, accountID int64, want string) {
	t.Helper()
	resp := get(t, fmt.Sprintf("/accounts/%d", accountID))
	requireStatus(t, resp, http.StatusOK)
	var acc account
	decode(t, resp, &acc)
	if acc.Balance.String() != want {
		t.Errorf("balance = %s, want %s", acc.Balance, want)
	}
}

// transactionBody writes the amount as a raw JSON number, exactly as given.
func transactionBody(accountID, operationTypeID int64, amount string) string {
	return fmt.Sprintf(`{"account_id":%d,"operation_type_id":%d,"amount":%s}`, accountID, operationTypeID, amount)
}

func get(t *testing.T, path string) response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, baseURL+path, http.NoBody)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	return do(t, req)
}

func post(t *testing.T, path, body string, header map[string]string) response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, baseURL+path, bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for name, value := range header {
		req.Header.Set(name, value)
	}
	return do(t, req)
}

func do(t *testing.T, req *http.Request) response {
	t.Helper()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL.Path, err)
	}
	defer func() { _ = resp.Body.Close() }() // the body is fully read below
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: read body: %v", req.Method, req.URL.Path, err)
	}
	return response{status: resp.StatusCode, header: resp.Header, body: body}
}

func requireStatus(t *testing.T, resp response, want int) {
	t.Helper()
	if resp.status != want {
		t.Fatalf("status = %d, want %d; body: %s", resp.status, want, resp.body)
	}
}

// requireProblem checks the status and that the body is an RFC 9457
// problem carrying the same status.
func requireProblem(t *testing.T, resp response, want int) {
	t.Helper()
	requireStatus(t, resp, want)
	if ct := resp.header.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Errorf("Content-Type = %q, want application/problem+json", ct)
	}
	var p problem
	decode(t, resp, &p)
	if p.Status != want || p.Detail == "" {
		t.Errorf("problem = %+v, want status %d and a detail", p, want)
	}
}

func decodeTransaction(t *testing.T, resp response) transaction {
	t.Helper()
	var tx transaction
	decode(t, resp, &tx)
	return tx
}

// decode keeps JSON numbers as text, so amounts are compared exactly.
func decode(t *testing.T, resp response, v any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(resp.body))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		t.Fatalf("decode %s: %v", resp.body, err)
	}
}
