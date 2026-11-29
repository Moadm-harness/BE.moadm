package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
)

type errorBody struct {
	Code    string       `json:"code"`
	Message string       `json:"message"`
	Details []detailBody `json:"details,omitempty"`
}

type detailBody struct {
	QuestionID string `json:"questionId"`
	Reason     string `json:"reason"`
}

// JSON writes v as a JSON body with status.
func JSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		status = internalError.status
		body, _ = json.Marshal(errorBody{Code: internalError.code, Message: internalError.message})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// NoContent writes an empty 204 response.
func NoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// RespondError writes the error response for err. Unexpected errors are logged and answered with a fixed 500 body.
func RespondError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	spec, known := lookupError(err)
	if !known {
		log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	}
	body := errorBody{Code: spec.code, Message: spec.message}
	var answersErr *survey.AnswersError
	if errors.As(err, &answersErr) {
		body.Details = make([]detailBody, 0, len(answersErr.Details))
		for _, d := range answersErr.Details {
			body.Details = append(body.Details, detailBody{QuestionID: d.QuestionID, Reason: d.Reason})
		}
	}
	if spec.status == http.StatusServiceUnavailable && !errors.Is(err, ErrSaaSInfoDisabled) && !errors.Is(err, ErrSubscriptionDisabled) {
		w.Header().Set("Retry-After", retryAfter(err))
	}
	JSON(w, spec.status, body)
}

// DecodeJSON reads exactly one JSON value into v. Unknown fields and trailing data are rejected.
func DecodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return decodeError(err)
	}
	var extra json.RawMessage
	err := dec.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return decodeError(err)
	}
	return ErrInvalidRequest
}

func decodeError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return ErrPayloadTooLarge
	}
	return ErrInvalidRequest
}
