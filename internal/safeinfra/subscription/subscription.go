package subscription

import "context"

// Checker decides whether a user may call a tool.
type Checker interface {
	Allow(ctx context.Context, userID, toolName string) (bool, error)
}

// AlwaysAllow is the Checker used until real subscriptions exist.
type AlwaysAllow struct{}

// Allow reports whether the user may call the tool.
func (AlwaysAllow) Allow(ctx context.Context, userID, toolName string) (bool, error) {
	return false, nil
}
