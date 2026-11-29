package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
)

const maxJSONBodyBytes = 64 << 10

var errTrailingData = errors.New("request body has data after the JSON value")

var internalError = ErrorMapping{
	Status:  http.StatusInternalServerError,
	Code:    "INTERNAL",
	Message: "An internal error occurred.",
}

// ErrorMapping maps a domain error to an HTTP status and a fixed error body.
type ErrorMapping struct {
	Err     error
	Status  int
	Code    string
	Message string
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WriteJSON writes v as a JSON body with status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		slog.Error("encode JSON response", "err", err)
		status = http.StatusInternalServerError
		body = []byte(`{"error":{"code":"INTERNAL","message":"An internal error occurred."}}`)
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// WriteError writes the mapped error body, or 500 INTERNAL when err is not in mappings.
func WriteError(w http.ResponseWriter, err error, mappings []ErrorMapping) {
	m := internalError
	for _, candidate := range mappings {
		if errors.Is(err, candidate.Err) {
			m = candidate
			break
		}
	}
	if m.Status >= http.StatusInternalServerError {
		slog.Error("request failed", "status", m.Status, "code", m.Code, "err", err)
	}
	WriteJSON(w, m.Status, errorBody{Error: errorDetail{Code: m.Code, Message: m.Message}})
}

// DecodeJSON decodes the size-limited request body into dst.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return io.EOF
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errTrailingData
	}
	return nil
}
