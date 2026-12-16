package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

// unexpectedErrorDetail is all a client learns about an error the API does
// not expect; the error itself is only logged.
const unexpectedErrorDetail = "an unexpected error occurred"

// problem is an RFC 9457 problem details object. Every problem uses the
// "about:blank" type, so its title is the status text and detail says what
// went wrong (ADR-0006).
type problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail"`
}

// errorStatuses is the one place that maps an expected error to the status
// a client receives. Anything not listed is unexpected: 500.
var errorStatuses = []struct {
	err    error
	status int
}{
	{errMalformedBody, http.StatusBadRequest},
	{errInvalidPathID, http.StatusBadRequest},
	{errBodyTooLarge, http.StatusRequestEntityTooLarge},
	{errInvalidField, http.StatusUnprocessableEntity},
	{ledger.ErrDocumentNumberTaken, http.StatusConflict},
	{ledger.ErrInvalidDocumentNumber, http.StatusUnprocessableEntity},
	{ledger.ErrInvalidAccountID, http.StatusUnprocessableEntity},
	{ledger.ErrInvalidAmount, http.StatusUnprocessableEntity},
	{ledger.ErrUnknownOperationType, http.StatusUnprocessableEntity},
	{ledger.ErrInvalidIdempotencyKey, http.StatusUnprocessableEntity},
	{ledger.ErrIdempotencyKeyReused, http.StatusUnprocessableEntity},
	{ledger.ErrInsufficientBalance, http.StatusUnprocessableEntity},
	{ledger.ErrBalanceOutOfRange, http.StatusUnprocessableEntity},
	// A transaction naming an unknown account is a validation failure of the
	// request body; GET /accounts/:accountId answers 404 itself (ADR-0006).
	{ledger.ErrAccountNotFound, http.StatusUnprocessableEntity},
}

// writeError answers with the problem errorStatuses maps err to. An
// unexpected error is logged and answered with a generic 500.
func (h handler) writeError(c *gin.Context, err error) {
	for _, mapping := range errorStatuses {
		if errors.Is(err, mapping.err) {
			writeProblem(c, mapping.status, err.Error())
			return
		}
	}
	h.logger.ErrorContext(c.Request.Context(), "unexpected error serving request",
		slog.Any("error", err), slog.String("method", c.Request.Method), slog.String("path", c.Request.URL.Path))
	writeProblem(c, http.StatusInternalServerError, unexpectedErrorDetail)
}

func writeProblem(c *gin.Context, status int, detail string) {
	// gin keeps a Content-Type that is already set instead of its JSON default.
	c.Header("Content-Type", "application/problem+json")
	c.AbortWithStatusJSON(status, problem{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: status,
		Detail: detail,
	})
}
