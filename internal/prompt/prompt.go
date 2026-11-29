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

// Message returns the user guidance for a dialog error, or "" when err is not a dialog error.
func Message(err error) string {
	switch {
	case errors.Is(err, ErrCanceled):
		return "비밀번호 입력을 취소했습니다"
	case errors.Is(err, ErrTimeout):
		return "비밀번호 입력 시간(60초)이 지났습니다"
	case errors.Is(err, ErrUnavailable):
		msg := "비밀번호 창을 표시할 수 없습니다 (화면이 없는 환경일 수 있습니다). 데스크톱 세션에서 다시 실행하십시오"
		if err.Error() != ErrUnavailable.Error() {
			msg += " (" + err.Error() + ")"
		}
		return msg
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "요청이 끝나서 비밀번호 입력을 멈췄습니다"
	}
	return ""
}

// Serialize returns a Prompter that shows at most one dialog at a time.
func Serialize(p Prompter) Prompter {
	return &serial{next: p, slot: make(chan struct{}, 1)}
}

type serial struct {
	next Prompter
	slot chan struct{}
}

func (s *serial) Password(ctx context.Context, r Request) (string, error) {
	select {
	case s.slot <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-s.slot }()
	return s.next.Password(ctx, r)
}

const dialogTimeout = 60 * time.Second

// Why: the time limit starts when the dialog shows, so waiting behind another dialog does not use it up.
func withDialogTimeout(ctx context.Context, d time.Duration, show func(context.Context) (string, error)) (string, error) {
	dctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	pw, err := show(dctx)
	if err != nil && ctx.Err() == nil && errors.Is(dctx.Err(), context.DeadlineExceeded) {
		return "", ErrTimeout
	}
	return pw, err
}

func headless(goos string, getenv func(string) string) bool {
	switch goos {
	case "windows", "darwin":
		return false
	}
	return getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == ""
}
