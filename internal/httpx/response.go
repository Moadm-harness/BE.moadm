package httpx

import "net/http"

// ErrorMapping maps a domain error to an HTTP status and a fixed error body.
type ErrorMapping struct {
	Err     error
	Status  int
	Code    string
	Message string
}

// WriteJSON writes v as a JSON body with status.
func WriteJSON(w http.ResponseWriter, status int, v any) {}

// WriteError writes the mapped error body, or 500 INTERNAL when err is not in mappings.
func WriteError(w http.ResponseWriter, err error, mappings []ErrorMapping) {}

// DecodeJSON decodes the size-limited request body into dst.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	return nil
}
