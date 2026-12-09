package ledger

import "errors"

// maxIdempotencyKeyLength is the longest idempotency key a client may send.
const maxIdempotencyKeyLength = 255

var (
	// ErrInvalidIdempotencyKey reports a key that is not 1 to 255 visible
	// ASCII characters.
	ErrInvalidIdempotencyKey = errors.New("invalid idempotency key: must be 1 to 255 visible ASCII characters")
	// ErrIdempotencyKeyReused reports a key already used by a request with
	// different content.
	ErrIdempotencyKeyReused = errors.New("idempotency key already used for a different request")
)

// IdempotencyKey is the client-chosen token that marks repeated submissions
// of the same transaction request. Only ParseIdempotencyKey builds a non-zero
// value, so an IdempotencyKey in hand is always valid.
type IdempotencyKey struct {
	value string
}

// ParseIdempotencyKey checks the key a client sent: 1 to 255 characters, each
// visible ASCII (0x21 to 0x7E), so no spaces, control or non-ASCII
// characters.
func ParseIdempotencyKey(text string) (IdempotencyKey, error) {
	if len(text) == 0 || len(text) > maxIdempotencyKeyLength {
		return IdempotencyKey{}, ErrInvalidIdempotencyKey
	}
	for i := range len(text) {
		if text[i] < '!' || text[i] > '~' {
			return IdempotencyKey{}, ErrInvalidIdempotencyKey
		}
	}
	return IdempotencyKey{value: text}, nil
}

// String returns the key as the client sent it.
func (k IdempotencyKey) String() string {
	return k.value
}
