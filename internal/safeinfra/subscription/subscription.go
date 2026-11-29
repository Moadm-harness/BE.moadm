package subscription

import "context"

// Checker decides whether a user may call a tool.
type Checker interface {
	Allow(ctx context.Context, userID, toolName string) (bool, error)
}

// AlwaysAllow is the Checker used until real subscriptions exist.
type AlwaysAllow struct{}

// Allow reports whether the user may call the tool. It always allows.
func (AlwaysAllow) Allow(context.Context, string, string) (bool, error) {
	return true, nil
}
