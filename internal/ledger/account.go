package ledger

import "errors"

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

// Account identifies a cardholder by their document number. ID is assigned
// when the account is stored.
type Account struct {
	ID             int64
	DocumentNumber DocumentNumber
}
