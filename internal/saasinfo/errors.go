package saasinfo

import (
	"errors"
	"fmt"
	"strings"
)

var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrNotFound        = errors.New("not found")
)

const maxEchoRunes = 64

// NotFoundError names the requested ids that do not exist and lists the valid ids.
type NotFoundError struct {
	Missing []string
	Valid   []string
}

func (e *NotFoundError) Error() string {
	quoted := make([]string, 0, len(e.Missing))
	for _, id := range e.Missing {
		quoted = append(quoted, fmt.Sprintf("%q", echo(id)))
	}
	var b strings.Builder
	if len(quoted) == 1 {
		b.WriteString("provider not found: ")
	} else {
		b.WriteString("providers not found: ")
	}
	b.WriteString(strings.Join(quoted, ", "))
	if len(e.Valid) > 0 {
		b.WriteString("; valid ids: ")
		b.WriteString(strings.Join(e.Valid, ", "))
	}
	return b.String()
}

func (e *NotFoundError) Is(target error) bool { return target == ErrNotFound }

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidArgument, fmt.Sprintf(format, args...))
}

// Why: user input is echoed in tool errors, so it is cut to keep messages short.
func echo(s string) string {
	r := []rune(s)
	if len(r) <= maxEchoRunes {
		return s
	}
	return string(r[:maxEchoRunes])
}
