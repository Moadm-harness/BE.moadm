package httpx

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

// ErrUnauthorized marks a request without a valid access token.
var ErrUnauthorized = errors.New("httpx: unauthorized")

// UnauthorizedMapping maps ErrUnauthorized to 401 UNAUTHORIZED.
var UnauthorizedMapping = ErrorMapping{
	Err:     ErrUnauthorized,
	Status:  http.StatusUnauthorized,
	Code:    "UNAUTHORIZED",
	Message: "A valid access token is required.",
}

type userIDKey struct{}

// RequireAuth rejects requests without a valid Bearer access token.
func RequireAuth(verify func(token string) (userID string, err error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := bearerToken(r.Header.Get("Authorization"))
			if !ok {
				WriteError(w, ErrUnauthorized, []ErrorMapping{UnauthorizedMapping})
				return
			}
			userID, err := verify(token)
			if err != nil || userID == "" {
				WriteError(w, ErrUnauthorized, []ErrorMapping{UnauthorizedMapping})
				return
			}
			next.ServeHTTP(w, r.WithContext(WithUserID(r.Context(), userID)))
		})
	}
}

// WithUserID returns a context that carries the authenticated user ID.
func WithUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, userIDKey{}, userID)
}

// UserID returns the authenticated user ID from ctx.
func UserID(ctx context.Context) (string, bool) {
	userID, ok := ctx.Value(userIDKey{}).(string)
	return userID, ok && userID != ""
}

func bearerToken(header string) (string, bool) {
	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}
