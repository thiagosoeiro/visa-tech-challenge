// Package ledger holds the cardholder account domain: accounts, transactions,
// operation types and money, with their invariants. It imports only the
// standard library.
package ledger

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Amount is a money value in cents (minor units). Money is never a float:
// see ADR-0003.
type Amount int64

const (
	centsPerUnit   = 100 // cents in one whole currency unit
	fractionDigits = 2   // decimal places of a cent-precise amount
)

// ErrInvalidAmount is the family of every amount the client may not send.
// Each specific error below wraps it, so callers can check either one with
// errors.Is.
var ErrInvalidAmount = errors.New("invalid amount")

var (
	// ErrAmountMalformed reports text that is not digits with an optional
	// "." and fraction digits (empty, letters, exponent notation, "+1",
	// ".5", "5.").
	ErrAmountMalformed = fmt.Errorf("%w: must be a decimal number such as 123.45", ErrInvalidAmount)
	// ErrAmountNotPositive reports zero or a negative amount.
	ErrAmountNotPositive = fmt.Errorf("%w: must be greater than zero", ErrInvalidAmount)
	// ErrAmountTooPrecise reports more than two fraction digits, trailing
	// zeros included ("10.500").
	ErrAmountTooPrecise = fmt.Errorf("%w: must have at most %d decimal places", ErrInvalidAmount, fractionDigits)
	// ErrAmountOutOfRange reports an amount whose cents do not fit in int64.
	ErrAmountOutOfRange = fmt.Errorf("%w: too large", ErrInvalidAmount)
)

// ParseAmount reads the positive decimal amount a client states, such as
// "123.45", "1.5" or "1", exactly from its text into cents.
func ParseAmount(text string) (Amount, error) {
	if strings.HasPrefix(text, "-") && isDecimal(text[1:]) {
		return 0, ErrAmountNotPositive
	}
	if !isDecimal(text) {
		return 0, ErrAmountMalformed
	}

	whole, fraction, _ := strings.Cut(text, ".")
	if len(fraction) > fractionDigits {
		return 0, ErrAmountTooPrecise
	}
	fraction += strings.Repeat("0", fractionDigits-len(fraction))

	cents, err := strconv.ParseInt(whole+fraction, 10, 64)
	if err != nil {
		// The text is already known to be ASCII digits, so ParseInt can only
		// fail with strconv.ErrRange.
		return 0, ErrAmountOutOfRange
	}
	if cents == 0 {
		return 0, ErrAmountNotPositive
	}
	return Amount(cents), nil
}

// String renders the amount as a signed decimal with exactly two fraction
// digits: "123.45", "-50.00", "0.05".
func (a Amount) String() string {
	sign := ""
	// Negating in uint64 also covers math.MinInt64, whose absolute value
	// does not fit in int64.
	magnitude := uint64(a) // #nosec G115 -- two's complement reinterpretation, sign handled below
	if a < 0 {
		sign = "-"
		magnitude = -magnitude
	}
	return fmt.Sprintf("%s%d.%02d", sign, magnitude/centsPerUnit, magnitude%centsPerUnit)
}

// isDecimal reports whether text is one or more ASCII digits, optionally
// followed by "." and one or more ASCII digits.
func isDecimal(text string) bool {
	whole, fraction, hasPoint := strings.Cut(text, ".")
	return isDigits(whole) && (!hasPoint || isDigits(fraction))
}

func isDigits(text string) bool {
	if text == "" {
		return false
	}
	for i := range len(text) {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return true
}
