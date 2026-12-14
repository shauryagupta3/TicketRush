package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
)

// WriteJSON writes v as a JSON response with the given status. The value is
// encoded before anything is sent, so an encoding failure returns an error and
// leaves the response untouched for the caller to report.
func WriteJSON(w http.ResponseWriter, status int, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode JSON response: %w", err)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, err = w.Write(append(b, '\n'))
	return err
}

// DecodeJSON reads the request body as exactly one JSON value into dst.
//
// It requires Content-Type application/json, limits the body to maxBytes,
// rejects fields dst does not have (so a typo in a field name is an error, not
// a silently ignored value) and rejects trailing data. Every failure is an
// *apperr.Error ready for WriteError.
func DecodeJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return apperr.ErrUnsupportedMediaType
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		return decodeError(err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return apperr.ErrTooLarge
		}
		return apperr.ErrValidation.WithMessage("The request body must contain a single JSON value.")
	}
	return nil
}

func decodeError(err error) error {
	var (
		maxErr    *http.MaxBytesError
		syntaxErr *json.SyntaxError
		typeErr   *json.UnmarshalTypeError
	)
	switch {
	case errors.As(err, &maxErr):
		return apperr.ErrTooLarge
	case errors.Is(err, io.EOF):
		return apperr.ErrValidation.WithMessage("The request body is empty.")
	case errors.As(err, &syntaxErr):
		return apperr.ErrValidation.WithMessage(fmt.Sprintf("The request body is not valid JSON (at byte %d).", syntaxErr.Offset))
	case errors.Is(err, io.ErrUnexpectedEOF):
		return apperr.ErrValidation.WithMessage("The request body is not valid JSON.")
	case errors.As(err, &typeErr) && typeErr.Field != "":
		return apperr.FieldErrors(map[string]string{typeErr.Field: "must be " + jsonTypeName(typeErr.Type.Kind().String())})
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		field := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
		return apperr.FieldErrors(map[string]string{field: "is not a known field"})
	default:
		return apperr.ErrValidation.WithMessage("The request body could not be read.").WithCause(err)
	}
}

// jsonTypeName turns a Go kind into the word a client would use.
func jsonTypeName(goKind string) string {
	switch goKind {
	case "string":
		return "a string"
	case "bool":
		return "true or false"
	case "slice", "array":
		return "an array"
	case "map", "struct":
		return "an object"
	case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64":
		return "an integer"
	case "float32", "float64":
		return "a number"
	default:
		return "a " + goKind
	}
}
