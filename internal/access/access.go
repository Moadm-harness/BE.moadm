package access

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/audit"
	"github.com/Moadm-harness/BE.moadm/internal/prompt"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

const (
	ResultOK                 = "ok"
	ResultRemoteAllowCleared = "ok:remote_allow_cleared"
	ResultWrongPassword      = "denied:wrong_password"
	ResultCanceled           = "denied:canceled"
	ResultTimeout            = "denied:timeout"
	ResultUnavailable        = "denied:unavailable"
	ResultNotFound           = "error:not_found"
	ResultAccountTampered    = "error:account_tampered"
	ResultError              = "error"
)

// ErrAuditUnavailable means the access record could not be written, so the value was not exposed.
var ErrAuditUnavailable = errors.New("접근 기록을 쓸 수 없어서 값을 내보내지 않았습니다")

// Guard runs operations that need one master password.
type Guard struct {
	Vault    *vault.Vault
	Prompter prompt.Prompter
	Audit    audit.Logger
	Now      func() time.Time
	Stderr   io.Writer
}

// Op is one guarded operation.
type Op struct {
	Action, Name, Channel, Host string
	Precheck                    func() error
	Run                         func(pw string) (result string, err error)
	ExposesValue                bool
	Emit                        func() error
}

// Do runs op: Precheck, password dialog, Run, access record, Emit.
func (g *Guard) Do(ctx context.Context, op Op) error {
	if op.Precheck != nil {
		if err := op.Precheck(); err != nil {
			g.Record(op.Action, names(op.Name), op.Channel, ErrorResult(err))
			return err
		}
	}
	pw, err := g.Prompter.Password(ctx, prompt.Request{Action: op.Action, Name: op.Name, Channel: op.Channel, Host: op.Host})
	if err != nil {
		g.Record(op.Action, names(op.Name), op.Channel, DeniedResult(err))
		return err
	}
	result, err := op.Run(pw)
	if err != nil {
		g.Record(op.Action, names(op.Name), op.Channel, ErrorResult(err))
		return err
	}
	if result == "" {
		result = ResultOK
	}
	logErr := g.Write(op.Action, names(op.Name), op.Channel, result)
	if logErr != nil {
		if op.ExposesValue {
			return fmt.Errorf("%w: %w", ErrAuditUnavailable, logErr)
		}
		g.warn(logErr)
	}
	if op.Emit != nil {
		return op.Emit()
	}
	return nil
}

// Write writes one access record with the current time.
func (g *Guard) Write(action string, names []string, channel, result string) error {
	now := time.Now
	if g.Now != nil {
		now = g.Now
	}
	return g.Audit.Write(audit.Entry{Time: now(), Action: action, Names: names, Channel: channel, Result: result})
}

// Record writes one access record and only warns on Stderr when it cannot be written.
func (g *Guard) Record(action string, names []string, channel, result string) {
	if err := g.Write(action, names, channel, result); err != nil {
		g.warn(err)
	}
}

func (g *Guard) warn(err error) {
	if g.Stderr != nil {
		_, _ = fmt.Fprintf(g.Stderr, "경고: 접근 기록을 쓰지 못했습니다: %v\n", err)
	}
}

// DeniedResult maps a password dialog error to an access record result.
func DeniedResult(err error) string {
	switch {
	case errors.Is(err, prompt.ErrTimeout):
		return ResultTimeout
	case errors.Is(err, prompt.ErrUnavailable):
		return ResultUnavailable
	default:
		return ResultCanceled
	}
}

// ErrorResult maps an operation error to an access record result.
func ErrorResult(err error) string {
	switch {
	case errors.Is(err, vault.ErrWrongPassword):
		return ResultWrongPassword
	case errors.Is(err, vault.ErrNotFound):
		return ResultNotFound
	case errors.Is(err, vault.ErrAccountTampered):
		return ResultAccountTampered
	default:
		return ResultError
	}
}

func names(name string) []string {
	if name == "" {
		return nil
	}
	return []string{name}
}
