package prompt

import (
	"context"
	"errors"
	"time"
)

// Request describes what the password dialog asks for.
type Request struct{ Action, Name, Channel, Host, Label string }

// Prompter asks the user for the master password.
type Prompter interface {
	Password(ctx context.Context, r Request) (string, error)
}

// ErrCanceled means the user closed or canceled the dialog.
var ErrCanceled = errors.New("prompt: canceled")

// ErrTimeout means the dialog was not answered in time.
var ErrTimeout = errors.New("prompt: timeout")

// ErrUnavailable means the dialog cannot be shown on this system.
var ErrUnavailable = errors.New("prompt: unavailable")

// Serialize returns a Prompter that shows at most one dialog at a time.
func Serialize(p Prompter) Prompter {
	return nil
}

const dialogTimeout = 0 * time.Second

func withDialogTimeout(ctx context.Context, d time.Duration, show func(context.Context) (string, error)) (string, error) {
	return "", nil
}

func headless(goos string, getenv func(string) string) bool {
	return false
}
