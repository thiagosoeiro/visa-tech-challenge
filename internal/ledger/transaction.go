package ledger

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// ErrInvalidAccountID reports an account id that is not positive.
var ErrInvalidAccountID = errors.New("invalid account id: must be greater than zero")

// Transaction is one operation a cardholder performed, recorded against an
// account. Amount is signed by the operation type: negative for a debit
// operation, positive for a credit voucher. ID is assigned when the
// transaction is stored.
type Transaction struct {
	ID            int64
	AccountID     int64
	OperationType OperationType
	Amount        Amount
	EventDate     time.Time
}

// NewTransaction builds the transaction a client requested from the positive
// amount they stated, applying the operation type's sign and recording the
// event date in UTC.
func NewTransaction(accountID int64, opType OperationType, amount Amount, eventDate time.Time) (Transaction, error) {
	if accountID <= 0 {
		return Transaction{}, ErrInvalidAccountID
	}
	if _, err := ParseOperationType(int64(opType)); err != nil {
		return Transaction{}, err
	}
	if amount <= 0 {
		return Transaction{}, ErrAmountNotPositive
	}
	return Transaction{
		AccountID:     accountID,
		OperationType: opType,
		Amount:        opType.SignedAmount(amount),
		EventDate:     eventDate.UTC(),
	}, nil
}

// Fingerprint identifies the content of the request that produced the
// transaction: the SHA-256 hex of its account id, operation type id and
// amount in cents. ID and EventDate are left out, so a replay of the same
// request matches. The signed amount maps one-to-one to the stated amount
// for a given operation type.
//
// Trade-off: hashing the canonical command instead of the raw body bytes, so
// whitespace or JSON key order do not make a different request. The format
// is stored with each transaction and must never change.
func (t Transaction) Fingerprint() string {
	canonical := fmt.Sprintf("%d:%d:%d", t.AccountID, t.OperationType, t.Amount)
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}
