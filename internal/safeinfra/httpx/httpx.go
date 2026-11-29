package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

// MaxBodyBytes is the largest request body the server reads.
const MaxBodyBytes = 1 << 20

const (
	CodeInvalidArgument = "INVALID_ARGUMENT"
	CodePayloadTooLarge = "PAYLOAD_TOO_LARGE"
	CodeUnauthorized    = "UNAUTHORIZED"
	CodeNotFound        = "NOT_FOUND"
	CodeInternal        = "INTERNAL_ERROR"

	CodeInvalidEmail        = "INVALID_EMAIL"
	CodeRateLimited         = "RATE_LIMITED"
	CodeMailUnavailable     = "MAIL_UNAVAILABLE"
	CodeInvalidLoginToken   = "INVALID_LOGIN_TOKEN"
	CodeUnsupportedProvider = "UNSUPPORTED_PROVIDER"
	CodeAliasConflict       = "ALIAS_CONFLICT"
	CodeCredentialInvalid   = "CREDENTIAL_INVALID" //nolint:gosec // Why: an error code, not a credential.
	CodeUpstream            = "UPSTREAM_ERROR"
)

// ErrBodyTooLarge is returned by DecodeJSON when the body is over MaxBodyBytes.
var ErrBodyTooLarge = errors.New("request body is too large")

// ErrBadJSON is returned by DecodeJSON when the body is not one JSON object.
var ErrBadJSON = errors.New("request body must be one JSON object")

// ErrorBody is the REST error response.
type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WriteJSON writes v as a JSON response.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Default().Warn("write response", "error", err)
	}
}

// WriteError writes a REST error response.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, ErrorBody{Code: code, Message: message})
}

// WriteInternal logs err and writes a 500 response without details.
func WriteInternal(w http.ResponseWriter, r *http.Request, err error) {
	slog.Default().Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	WriteError(w, http.StatusInternalServerError, CodeInternal, "internal server error")
}

// DecodeJSON reads one JSON object from the request body into v.
func DecodeJSON(r *http.Request, v any) error {
	fail := func(err error) error {
		if IsTooLarge(err) {
			return ErrBodyTooLarge
		}
		return ErrBadJSON
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return fail(err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return fail(err)
	}
	return nil
}

// WriteDecodeError writes the REST response for a DecodeJSON error.
func WriteDecodeError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrBodyTooLarge) {
		WriteError(w, http.StatusRequestEntityTooLarge, CodePayloadTooLarge, "request body is over 1 MB")
		return
	}
	WriteError(w, http.StatusBadRequest, CodeInvalidArgument, ErrBadJSON.Error())
}

// IsTooLarge reports whether err comes from a body over the MaxBytesReader limit.
func IsTooLarge(err error) bool {
	var mbe *http.MaxBytesError
	return errors.As(err, &mbe)
}

// LimitBody caps every request body at n bytes.
func LimitBody(next http.Handler, n int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, n)
		}
		next.ServeHTTP(w, r)
	})
}

// Origin returns the scheme and host of a base URL, as browsers send it in the Origin header.
func Origin(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// CORS allows cross-origin calls from one origin and answers preflight requests before routing.
func CORS(allowedOrigin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		preflight := r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
		if origin != "" {
			w.Header().Add("Vary", "Origin")
		}
		if origin != "" && origin == allowedOrigin {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			if preflight {
				h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				h.Set("Access-Control-Max-Age", "600")
			}
		}
		if preflight {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// BearerToken returns the token of an "Authorization: Bearer" header.
func BearerToken(r *http.Request) (string, bool) {
	fields := strings.Fields(r.Header.Get("Authorization"))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "bearer") {
		return "", false
	}
	return fields[1], true
}

// VerifyFunc checks a raw browser token and returns its user ID.
type VerifyFunc func(ctx context.Context, raw string) (userID string, err error)

type userKey struct{}

// RequireUser rejects requests without a valid browser JWT and stores the user ID in the context.
func RequireUser(verify VerifyFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := BearerToken(r)
			if !ok {
				WriteError(w, http.StatusUnauthorized, CodeUnauthorized, "a bearer access token is required")
				return
			}
			userID, err := verify(r.Context(), raw)
			if err != nil || userID == "" {
				WriteError(w, http.StatusUnauthorized, CodeUnauthorized, "the access token is invalid or expired")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, userID)))
		})
	}
}

// UserID returns the user ID stored by RequireUser, or "" if there is none.
func UserID(ctx context.Context) string {
	id, _ := ctx.Value(userKey{}).(string)
	return id
}
