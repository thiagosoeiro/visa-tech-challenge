package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

type createAccountRequest struct {
	DocumentNumber string `json:"document_number"`
}

// accountResponse writes Balance as a JSON number from Amount.String, like
// a transaction's amount: always two decimals, never through a float.
type accountResponse struct {
	AccountID      int64       `json:"account_id"`
	DocumentNumber string      `json:"document_number"`
	Balance        json.Number `json:"balance"`
}

func newAccountResponse(account ledger.Account) accountResponse {
	return accountResponse{
		AccountID:      account.ID,
		DocumentNumber: account.DocumentNumber.String(),
		Balance:        json.Number(account.Balance.String()),
	}
}

func (h handler) createAccount(c *gin.Context) {
	var req createAccountRequest
	if err := decodeJSON(c, &req); err != nil {
		h.writeError(c, err)
		return
	}
	account, err := h.ledger.CreateAccount(c.Request.Context(), req.DocumentNumber)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.Header("Location", "/accounts/"+strconv.FormatInt(account.ID, 10))
	c.JSON(http.StatusCreated, newAccountResponse(account))
}

func (h handler) getAccount(c *gin.Context) {
	id, err := pathID(c, "accountId")
	if err != nil {
		h.writeError(c, err)
		return
	}
	account, err := h.ledger.GetAccount(c.Request.Context(), id)
	if errors.Is(err, ledger.ErrAccountNotFound) {
		// The requested resource itself is missing, unlike a transaction
		// naming an unknown account (422 in errorStatuses).
		writeProblem(c, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, newAccountResponse(account))
}
