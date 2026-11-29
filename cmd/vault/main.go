package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/access"
	"github.com/Moadm-harness/BE.moadm/internal/audit"
	"github.com/Moadm-harness/BE.moadm/internal/cli"
	"github.com/Moadm-harness/BE.moadm/internal/prompt"
	"github.com/Moadm-harness/BE.moadm/internal/vault"
	"github.com/Moadm-harness/BE.moadm/internal/vaultmcp"
)

const (
	appDirName     = "moadm-vault"
	listWait       = 15 * time.Second
	promptCooldown = 30 * time.Second
)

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
	if len(args) > 0 && args[0] == "mcp" {
		return runMCP(ctx, args[1:], v, guard)
	}
	return cli.Run(ctx, args, cli.Deps{
		Vault:      v,
		Guard:      guard,
		ReadSecret: cli.ReadSecretFrom(os.Stdin),
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
	})
}

func runMCP(ctx context.Context, args []string, v *vault.Vault, guard *access.Guard) int {
	if len(args) != 0 {
		_, _ = fmt.Fprintln(os.Stderr, "moadm-vault: mcp 명령은 인자를 받지 않습니다")
		return 1
	}
	srv := vaultmcp.New(ctx, vaultmcp.Deps{
		Vault:          v,
		Guard:          guard,
		Dial:           vaultmcp.NewHTTPDialer(),
		ListWait:       listWait,
		PromptCooldown: promptCooldown,
		Now:            time.Now,
	})
	err := srv.MCP().Run(ctx, &mcp.StdioTransport{})
	if cerr := srv.Close(); err == nil {
		err = cerr
	}
	if err != nil && ctx.Err() == nil {
		_, _ = fmt.Fprintf(os.Stderr, "moadm-vault: MCP 서버가 멈췄습니다: %v\n", err)
		return 1
	}
	return 0
}
