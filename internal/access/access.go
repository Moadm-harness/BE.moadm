package access

import (
	"context"
	"io"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/audit"
	"github.com/Moadm-harness/BE.moadm/internal/prompt"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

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
	return nil
}
