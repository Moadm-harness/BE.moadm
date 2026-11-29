package cli

import (
	"context"
	"io"
	"os"

	"github.com/Moadm-harness/BE.moadm/internal/access"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

// Deps are the dependencies of Run.
type Deps struct {
	Vault      *vault.Vault
	Guard      *access.Guard
	ReadSecret func() (string, error)
	Stdout     io.Writer
	Stderr     io.Writer
}

// Run executes one moadm-vault command and returns the exit code.
func Run(ctx context.Context, args []string, d Deps) int {
	return 0
}

// ReadSecretFrom returns a reader of one secret value from stdin.
func ReadSecretFrom(stdin *os.File) func() (string, error) {
	return nil
}
