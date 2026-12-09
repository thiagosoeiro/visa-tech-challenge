package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// maxBodyBytes caps a request body; a larger one is answered with 413.
const maxBodyBytes = 1 << 20

var (
	// errMalformedBody reports a body that is not exactly one JSON object
	// with known fields.
	errMalformedBody = errors.New("malformed request body")
	// errBodyTooLarge reports a body over maxBodyBytes.
	errBodyTooLarge = fmt.Errorf("request body exceeds %d bytes", maxBodyBytes)
	// errInvalidField reports well-formed JSON with a field of the wrong type.
	errInvalidField = errors.New("invalid field")
	// errInvalidPathID reports a path id that is not a positive integer.
	errInvalidPathID = errors.New("invalid account id: must be a positive integer")
)

// decodeJSON reads the request body, which must be a single JSON value of
// at most maxBodyBytes with no field dst does not declare, into dst.
// Numbers decoded into an interface are kept as json.Number, never float64.
func decodeJSON(c *gin.Context, dst any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		return decodeError(err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err != nil && isTooLarge(err) {
			return errBodyTooLarge
		}
		return fmt.Errorf("%w: body must hold a single JSON value", errMalformedBody)
	}
	return nil
}

func decodeError(err error) error {
	if isTooLarge(err) {
		return errBodyTooLarge
	}
	if errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: body is empty", errMalformedBody)
	}
	if typeErr, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		if typeErr.Field == "" { // the body itself, not one of its fields, has the wrong type
			return fmt.Errorf("%w: body must be a JSON object, not a JSON %s", errMalformedBody, typeErr.Value)
		}
		return fmt.Errorf("%w: %s cannot be a JSON %s", errInvalidField, typeErr.Field, typeErr.Value)
	}
	return fmt.Errorf("%w: %w", errMalformedBody, err)
}

func isTooLarge(err error) bool {
	_, ok := errors.AsType[*http.MaxBytesError](err)
	return ok
}

// pathID reads the path parameter name as a positive int64.
func pathID(c *gin.Context, name string) (int64, error) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, errInvalidPathID
	}
	return id, nil
}
