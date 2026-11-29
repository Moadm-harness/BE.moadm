package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/auth"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/config"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/store"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/subscription"
)

const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
	usage       = `usage:
  safeinfra                    start the server
  safeinfra subscription link --email user@example.com --subscription sub_...
  safeinfra subscription unlink --email user@example.com
  safeinfra subscription list
environment for subscription: DATABASE_PATH (default ./safeinfra.db)
`
)

type subscriptionCommand func(ctx context.Context, subs *store.Subscriptions) error

func runSubscription(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	cmd, ok := parseSubscription(args[0], args[1:], stdout, stderr)
	if !ok {
		return exitUsage
	}
	if err := withSubscriptions(getenv, stderr, cmd); err != nil {
		_, _ = fmt.Fprintln(stderr, "error:", err)
		return exitFailure
	}
	return exitOK
}

func parseSubscription(name string, rest []string, stdout, stderr io.Writer) (subscriptionCommand, bool) {
	fs := flag.NewFlagSet("subscription "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch name {
	case "link":
		rawEmail := fs.String("email", "", "email of a user who has logged in to Safe Infra")
		sub := fs.String("subscription", "", "Paddle subscription id (sub_...)")
		if fs.Parse(rest) != nil || fs.NArg() > 0 {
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
		return func(ctx context.Context, subs *store.Subscriptions) error {
			if err := subs.Link(ctx, email, *sub, time.Now()); err != nil {
				return explain(err, email)
			}
			_, _ = fmt.Fprintf(stderr, "linked %s to %s\n", email, *sub)
			return nil
		}, true
	case "unlink":
		rawEmail := fs.String("email", "", "email of a user who has logged in to Safe Infra")
		if fs.Parse(rest) != nil || fs.NArg() > 0 {
			return nil, false
		}
		email, ok := parseEmail(*rawEmail, stderr)
		if !ok {
			return nil, false
		}
		return func(ctx context.Context, subs *store.Subscriptions) error {
			if err := subs.Unlink(ctx, email); err != nil {
				return explain(err, email)
			}
			_, _ = fmt.Fprintf(stderr, "unlinked %s\n", email)
			return nil
		}, true
	case "list":
		if fs.Parse(rest) != nil || fs.NArg() > 0 {
			return nil, false
		}
		return func(ctx context.Context, subs *store.Subscriptions) error { return list(ctx, subs, stdout) }, true
	default:
		_, _ = fmt.Fprintf(stderr, "unknown subscription command %q\n%s", name, usage)
		return nil, false
	}
}

func parseEmail(raw string, stderr io.Writer) (string, bool) {
	email, ok := auth.NormalizeEmail(raw)
	if !ok {
		_, _ = fmt.Fprintln(stderr, "invalid --email: must be a plain mail address")
		return "", false
	}
	return email, true
}

func explain(err error, email string) error {
	switch {
	case errors.Is(err, subscription.ErrUserNotFound):
		return fmt.Errorf("no user with email %s; the user must log in to Safe Infra once first", email)
	case errors.Is(err, subscription.ErrNoLink):
		return fmt.Errorf("no subscription is linked to %s", email)
	default:
		return err
	}
}

func withSubscriptions(getenv func(string) string, stderr io.Writer, run subscriptionCommand) error {
	ctx := context.Background()
	path := config.DatabasePath(getenv)
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("database path %q: %w", path, err)
	}
	_, _ = fmt.Fprintf(stderr, "database: %s\n", abs)
	db, err := store.Open(abs)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = db.Close() }()
	if err := store.Migrate(ctx, db); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return run(ctx, store.NewSubscriptions(db))
}

func list(ctx context.Context, subs *store.Subscriptions, stdout io.Writer) error {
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
