package ledger

import (
	"errors"
	"math"
)

// Lengths of a valid document number: an individual's or a company's.
const (
	individualDocumentLength = 11
	companyDocumentLength    = 14
)

var (
	// ErrInvalidDocumentNumber reports a document number that is not exactly
	// 11 or 14 ASCII digits. The message never echoes the input, because a
	// document number identifies a person.
	ErrInvalidDocumentNumber = errors.New("invalid document number: must be 11 or 14 digits")
	// ErrAccountNotFound reports an account id that names no account.
	ErrAccountNotFound = errors.New("account not found")
	// ErrDocumentNumberTaken reports a document number that already
	// identifies another account.
	ErrDocumentNumberTaken = errors.New("document number already taken")
	// ErrInsufficientBalance reports a debit operation larger than the
	// account's balance.
	ErrInsufficientBalance = errors.New("insufficient balance")
	// ErrBalanceOutOfRange reports a credit that would take the balance
	// beyond what int64 cents can hold.
	ErrBalanceOutOfRange = errors.New("balance out of range: too large")
)

// DocumentNumber is the cardholder's national tax identifier: 11 digits for
// an individual, 14 for a company. Only ParseDocumentNumber builds a non-zero
// value, so a DocumentNumber in hand is always valid.
//
// Trade-off: a struct with an unexported field instead of a named string, so
// a plain conversion cannot skip validation; the cost is String() at the
// edges.
type DocumentNumber struct {
	value string
}

// ParseDocumentNumber checks the text a client sent and returns it as a
// DocumentNumber. It accepts ASCII digits only: no formatting, spaces or
// other scripts' digits, so one cardholder has exactly one spelling.
func ParseDocumentNumber(text string) (DocumentNumber, error) {
	if len(text) != individualDocumentLength && len(text) != companyDocumentLength {
		return DocumentNumber{}, ErrInvalidDocumentNumber
	}
	for i := range len(text) {
		if text[i] < '0' || text[i] > '9' {
			return DocumentNumber{}, ErrInvalidDocumentNumber
		}
	}
	return DocumentNumber{value: text}, nil
}

// String returns the digits of the document number.
func (d DocumentNumber) String() string {
	return d.value
}

// Account identifies a cardholder by their document number and holds their
// balance, which is never negative. ID is assigned when the account is
// stored, and a new account starts with a zero balance.
type Account struct {
	ID             int64
	DocumentNumber DocumentNumber
	Balance        Amount
}

// Apply returns the account with a recorded transaction amount (signed by its
// operation type) added to the balance. A debit operation larger than the
// balance fails with ErrInsufficientBalance; a credit the balance cannot hold
// fails with ErrBalanceOutOfRange.
func (a Account) Apply(amount Amount) (Account, error) {
	// With a non-negative balance, neither check can overflow: a debit adds a
	// negative to a non-negative, and a credit is compared before adding.
	if amount < 0 && a.Balance+amount < 0 {
		return Account{}, ErrInsufficientBalance
	}
	if amount > 0 && a.Balance > math.MaxInt64-amount {
		return Account{}, ErrBalanceOutOfRange
	}
	a.Balance += amount
	return a, nil
}
