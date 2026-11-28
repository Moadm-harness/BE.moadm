package httpx

import "context"

type accountIDKey struct{}

// WithAccountID stores the authenticated account ID in ctx.
func WithAccountID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, accountIDKey{}, id)
}

// AccountID returns the authenticated account ID, or "" when the request was not authenticated.
func AccountID(ctx context.Context) string {
	id, _ := ctx.Value(accountIDKey{}).(string)
	return id
}

// BearerScheme is the Authorization scheme for access tokens and account keys.
const BearerScheme = "Bearer"
