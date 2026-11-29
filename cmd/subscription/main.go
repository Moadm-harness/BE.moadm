package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/repository"
)

const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
	usage       = `usage:
  subscription link --email user@example.com --subscription sub_...
  subscription unlink --email user@example.com
  subscription list
environment: MOADM_DB_PATH (default ./data/moadm.db), also read from secret/.env
`
)

func main() {
	fileEnv, err := app.ReadEnvFile(filepath.Join("secret", ".env"))
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(exitFailure)
	}
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr, app.EnvLookup(fileEnv)))
}

type command func(ctx context.Context, d deps) error

type deps struct {
	subs     *auth.SQLiteSubscriptionStore
	accounts *repository.AccountRepository
}

func runCLI(args []string, stdout, stderr io.Writer, lookup func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	cmd, ok := parse(args[0], args[1:], stdout, stderr)
	if !ok {
		return exitUsage
	}
	if err := withDeps(lookup, stderr, cmd); err != nil {
		_, _ = fmt.Fprintln(stderr, "error:", err)
		return exitFailure
	}
	return exitOK
}

func parse(name string, rest []string, stdout, stderr io.Writer) (command, bool) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch name {
	case "link":
		rawEmail := fs.String("email", "", "account email")
		sub := fs.String("subscription", "", "Paddle subscription id (sub_...)")
		if fs.Parse(rest) != nil {
			return nil, false
		}
		email, ok := parseEmail(*rawEmail, stderr)
		if !ok {
			return nil, false
		}
		if !paddle.ValidSubscriptionID(*sub) {
			_, _ = fmt.Fprintln(stderr, "invalid --subscription: must match ^sub_[a-z0-9]{1,64}$")
			return nil, false
		}
		return func(ctx context.Context, d deps) error {
			id, err := accountID(ctx, d, email)
			if err != nil {
				return err
			}
			if err := d.subs.Link(ctx, id, *sub, time.Now()); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(stderr, "linked %s to %s\n", email, *sub)
			return nil
		}, true
	case "unlink":
		rawEmail := fs.String("email", "", "account email")
		if fs.Parse(rest) != nil {
			return nil, false
		}
		email, ok := parseEmail(*rawEmail, stderr)
		if !ok {
			return nil, false
		}
		return func(ctx context.Context, d deps) error {
			id, err := accountID(ctx, d, email)
			if err != nil {
				return err
			}
			if err := d.subs.Unlink(ctx, id); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(stderr, "unlinked %s\n", email)
			return nil
		}, true
	case "list":
		if fs.Parse(rest) != nil {
			return nil, false
		}
		return func(ctx context.Context, d deps) error { return list(ctx, d.subs, stdout) }, true
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n%s", name, usage)
		return nil, false
	}
}

func parseEmail(raw string, stderr io.Writer) (account.Email, bool) {
	email, err := account.NewEmail(raw)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "invalid --email: must be a valid account email")
		return account.Email{}, false
	}
	return email, true
}

func accountID(ctx context.Context, d deps, email account.Email) (string, error) {
	a, err := d.accounts.FindByEmail(ctx, email.String())
	if errors.Is(err, account.ErrNotFound) {
		return "", fmt.Errorf("%s 계정을 찾을 수 없습니다", email)
	}
	if err != nil {
		return "", err
	}
	return a.ID, nil
}

func withDeps(lookup func(string) (string, bool), stderr io.Writer, run command) error {
	ctx := context.Background()
	path := app.DBPath(lookup)
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("DB 경로 %q 해석 실패: %w", path, err)
	}
	_, _ = fmt.Fprintf(stderr, "database: %s\n", abs)
	db, err := app.OpenDatabase(ctx, abs, app.EmbeddedMigrations())
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	return run(ctx, deps{subs: auth.NewSQLiteSubscriptionStore(db), accounts: repository.NewAccountRepository(db)})
}

func list(ctx context.Context, subs *auth.SQLiteSubscriptionStore, stdout io.Writer) error {
	links, err := subs.List(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "EMAIL\tSUBSCRIPTION\tUPDATED")
	for _, l := range links {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", l.Email, l.SubscriptionID, l.UpdatedAt.Format(time.RFC3339))
	}
	return tw.Flush()
}
