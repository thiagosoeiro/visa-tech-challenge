package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

const (
	idempotencyKeyHeader     = "Idempotency-Key"
	idempotentReplayedHeader = "Idempotent-Replayed"
)

// createTransactionRequest holds the amount as decoded with UseNumber: a
// JSON number arrives as json.Number, with its exact text and no float in
// between; anything else (a string, a missing field) is not a json.Number.
type createTransactionRequest struct {
	AccountID       int64 `json:"account_id"`
	OperationTypeID int64 `json:"operation_type_id"`
	Amount          any   `json:"amount"`
}

// transactionResponse writes Amount as a JSON number from Amount.String, so
// it always has exactly two decimals and never goes through a float.
type transactionResponse struct {
	TransactionID   int64       `json:"transaction_id"`
	AccountID       int64       `json:"account_id"`
	OperationTypeID int64       `json:"operation_type_id"`
	Amount          json.Number `json:"amount"`
	EventDate       time.Time   `json:"event_date"`
}

func (h handler) createTransaction(c *gin.Context) {
	var key *ledger.IdempotencyKey // optional: nil without the header
	if values := c.Request.Header.Values(idempotencyKeyHeader); len(values) > 0 {
		parsed, err := parseIdempotencyKey(values)
		if err != nil {
			h.writeError(c, err)
			return
		}
		key = &parsed
	}
	var req createTransactionRequest
	if err := decodeJSON(c, &req); err != nil {
		h.writeError(c, err)
		return
	}
	// Trade-off: json.Number also accepts a quoted number, so the field is
	// decoded as any to tell a JSON string ("123.45") from a number (C2).
	amount, ok := req.Amount.(json.Number)
	if !ok {
		h.writeError(c, ledger.ErrAmountMalformed)
		return
	}

	result, err := h.ledger.CreateTransaction(c.Request.Context(), ledger.CreateTransactionCommand{
		AccountID:       req.AccountID,
		OperationTypeID: req.OperationTypeID,
		Amount:          amount.String(),
	}, key)
	if err != nil {
		h.writeError(c, err)
		return
	}

	tx := result.Transaction
	if result.Replayed {
		c.Header(idempotentReplayedHeader, "true")
	}
	c.Header("Location", "/transactions/"+strconv.FormatInt(tx.ID, 10))
	c.JSON(http.StatusCreated, transactionResponse{
		TransactionID:   tx.ID,
		AccountID:       tx.AccountID,
		OperationTypeID: int64(tx.OperationType),
		Amount:          json.Number(tx.Amount.String()),
		EventDate:       tx.EventDate.UTC(),
	})
}

// parseIdempotencyKey reads the values of an Idempotency-Key header that is
// present: it must hold exactly one valid key, so an empty or repeated header
// is rejected rather than treated as absent.
func parseIdempotencyKey(values []string) (ledger.IdempotencyKey, error) {
	if len(values) != 1 {
		return ledger.IdempotencyKey{}, ledger.ErrInvalidIdempotencyKey
	}
	return ledger.ParseIdempotencyKey(values[0])
}
