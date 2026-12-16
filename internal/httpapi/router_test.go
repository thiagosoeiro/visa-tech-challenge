package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/httpapi"
	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

// stubLedger answers with whatever its fields say and records what it was
// called with.
type stubLedger struct {
	account ledger.Account
	result  ledger.CreateTransactionResult
	err     error
	panics  bool

	gotDocument string
	gotID       int64
	gotCommand  ledger.CreateTransactionCommand
	gotKey      *ledger.IdempotencyKey
	called      bool
}

func (s *stubLedger) CreateAccount(_ context.Context, documentNumber string) (ledger.Account, error) {
	s.called, s.gotDocument = true, documentNumber
	if s.panics {
		panic("boom")
	}
	return s.account, s.err
}

func (s *stubLedger) GetAccount(_ context.Context, id int64) (ledger.Account, error) {
	s.called, s.gotID = true, id
	return s.account, s.err
}

func (s *stubLedger) CreateTransaction(
	_ context.Context, cmd ledger.CreateTransactionCommand, key *ledger.IdempotencyKey,
) (ledger.CreateTransactionResult, error) {
	s.called, s.gotCommand, s.gotKey = true, cmd, key
	return s.result, s.err
}

func serve(t *testing.T, stub *stubLedger, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	rec := httptest.NewRecorder()
	httpapi.NewRouter(stub, logger).ServeHTTP(rec, req)
	return rec
}

func newRequest(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

type problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail"`
}

// assertProblem checks rec holds an RFC 9457 problem with the given status
// whose detail contains detailPart.
func assertProblem(t *testing.T, rec *httptest.ResponseRecorder, status int, detailPart string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body %s", rec.Code, status, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("Content-Type = %q, want application/problem+json", got)
	}
	var p problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode problem %s: %v", rec.Body, err)
	}
	if p.Type != "about:blank" || p.Status != status || p.Title != http.StatusText(status) {
		t.Errorf("problem = %+v, want about:blank with status %d and its title", p, status)
	}
	if !strings.Contains(p.Detail, detailPart) {
		t.Errorf("detail = %q, want it to contain %q", p.Detail, detailPart)
	}
}

func mustDocument(t *testing.T, text string) ledger.DocumentNumber {
	t.Helper()
	document, err := ledger.ParseDocumentNumber(text)
	if err != nil {
		t.Fatalf("parse document number %q: %v", text, err)
	}
	return document
}

func TestCreateAccount(t *testing.T) {
	t.Parallel()
	stub := &stubLedger{account: ledger.Account{ID: 7, DocumentNumber: mustDocument(t, "12345678900")}}

	rec := serve(t, stub, newRequest(http.MethodPost, "/accounts", `{"document_number": "12345678900"}`))

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Location"); got != "/accounts/7" {
		t.Errorf("Location = %q, want /accounts/7", got)
	}
	if got, want := rec.Body.String(), `{"account_id":7,"document_number":"12345678900","balance":0.00}`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
	if stub.gotDocument != "12345678900" {
		t.Errorf("service got document %q, want 12345678900", stub.gotDocument)
	}
}

func TestCreateAccountFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		body       string
		serviceErr error
		wantStatus int
		wantDetail string
	}{
		{"invalid document number", `{"document_number": "123"}`, ledger.ErrInvalidDocumentNumber, http.StatusUnprocessableEntity, "invalid document number"},
		{"duplicate document number", `{"document_number": "12345678900"}`, ledger.ErrDocumentNumberTaken, http.StatusConflict, "already taken"},
		{"unexpected error", `{"document_number": "12345678900"}`, errors.New("connection refused"), http.StatusInternalServerError, "unexpected error"},
		{"document number as a JSON number", `{"document_number": 12345678900}`, nil, http.StatusUnprocessableEntity, "document_number"},
		{"malformed JSON", `{"document_number": `, nil, http.StatusBadRequest, "malformed"},
		{"empty body", ``, nil, http.StatusBadRequest, "empty"},
		{"unknown field", `{"document_number": "12345678900", "name": "x"}`, nil, http.StatusBadRequest, "unknown field"},
		{"JSON array instead of an object", `[{"document_number": "12345678900"}]`, nil, http.StatusBadRequest, "JSON object"},
		{"JSON string instead of an object", `"12345678900"`, nil, http.StatusBadRequest, "JSON object"},
		{"more than one JSON value", `{"document_number": "12345678900"} {}`, nil, http.StatusBadRequest, "single JSON value"},
		{"oversized body", `{"document_number": "` + strings.Repeat("1", 1<<20) + `"}`, nil, http.StatusRequestEntityTooLarge, "1048576 bytes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubLedger{err: tt.serviceErr}

			rec := serve(t, stub, newRequest(http.MethodPost, "/accounts", tt.body))

			assertProblem(t, rec, tt.wantStatus, tt.wantDetail)
			if tt.serviceErr == nil && stub.called {
				t.Error("service was called for a request the transport should reject")
			}
		})
	}
}

func TestUnexpectedErrorDetailIsGeneric(t *testing.T) {
	t.Parallel()
	stub := &stubLedger{err: errors.New("pq: password authentication failed")}

	rec := serve(t, stub, newRequest(http.MethodPost, "/accounts", `{"document_number": "12345678900"}`))

	if strings.Contains(rec.Body.String(), "password") {
		t.Errorf("500 body leaks the internal error: %s", rec.Body)
	}
}

func TestPanicIsRecoveredAsProblem(t *testing.T) {
	t.Parallel()
	stub := &stubLedger{panics: true}

	rec := serve(t, stub, newRequest(http.MethodPost, "/accounts", `{"document_number": "12345678900"}`))

	assertProblem(t, rec, http.StatusInternalServerError, "unexpected error")
}

func TestGetAccount(t *testing.T) {
	t.Parallel()
	stub := &stubLedger{account: ledger.Account{ID: 7, DocumentNumber: mustDocument(t, "12345678900"), Balance: 123405}}

	rec := serve(t, stub, newRequest(http.MethodGet, "/accounts/7", ""))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body)
	}
	if got, want := rec.Body.String(), `{"account_id":7,"document_number":"12345678900","balance":1234.05}`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
	if stub.gotID != 7 {
		t.Errorf("service got id %d, want 7", stub.gotID)
	}
}

func TestGetAccountFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		path       string
		serviceErr error
		wantStatus int
		wantDetail string
	}{
		{"unknown account", "/accounts/99", ledger.ErrAccountNotFound, http.StatusNotFound, "account not found"},
		{"unexpected error", "/accounts/7", errors.New("timeout"), http.StatusInternalServerError, "unexpected error"},
		{"non-numeric id", "/accounts/abc", nil, http.StatusBadRequest, "account id"},
		{"zero id", "/accounts/0", nil, http.StatusBadRequest, "account id"},
		{"negative id", "/accounts/-3", nil, http.StatusBadRequest, "account id"},
		{"id beyond int64", "/accounts/9223372036854775808", nil, http.StatusBadRequest, "account id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubLedger{err: tt.serviceErr}

			rec := serve(t, stub, newRequest(http.MethodGet, tt.path, ""))

			assertProblem(t, rec, tt.wantStatus, tt.wantDetail)
			if tt.serviceErr == nil && stub.called {
				t.Error("service was called for a request the transport should reject")
			}
		})
	}
}

func TestUnknownRouteIsProblem(t *testing.T) {
	t.Parallel()
	rec := serve(t, &stubLedger{}, newRequest(http.MethodGet, "/nowhere", ""))

	assertProblem(t, rec, http.StatusNotFound, "no route")
}
