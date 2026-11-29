package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/access"
	"github.com/Moadm-harness/BE.moadm/internal/audit"
	"github.com/Moadm-harness/BE.moadm/internal/cli"
	"github.com/Moadm-harness/BE.moadm/internal/prompt"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
)

const appDirName = "moadm-vault"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	// Why: an AI with a shell can set these to trust its own CA and read the TLS traffic to the server.
	_ = os.Unsetenv("SSL_CERT_FILE")
	_ = os.Unsetenv("SSL_CERT_DIR")

	base, err := os.UserConfigDir()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "moadm-vault: 사용자 설정 폴더를 찾을 수 없습니다: %v\n", err)
		return 1
	}
	dir := filepath.Join(base, appDirName)
	v := vault.Open(vault.Options{Dir: dir, Now: time.Now})
	guard := &access.Guard{
		Vault:    v,
		Prompter: prompt.Serialize(prompt.NewDialog()),
		Audit:    audit.NewFileLogger(dir),
		Now:      time.Now,
		Stderr:   os.Stderr,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return cli.Run(ctx, args, cli.Deps{
		Vault:      v,
		Guard:      guard,
		ReadSecret: cli.ReadSecretFrom(os.Stdin),
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
	})
}
