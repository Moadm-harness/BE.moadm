package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

const (
	defaultDBPath = "./moadm.db"
	exitOK        = 0
	exitFailure   = 1
	exitUsage     = 2
	usage         = `usage:
  apikey create --subscription sub_... [--label text]
  apikey list
  apikey revoke --id N
environment: DB_PATH (default ./moadm.db)
`
)

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

// Why: the plaintext key goes to stdout exactly once and nowhere else, so it can be piped to a secret store.
func runCLI(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	cmd, rest := args[0], args[1:]
	var run func(ctx context.Context, keys *auth.SQLiteKeyStore) error
	switch cmd {
	case "create":
		fs := newFlagSet("create", stderr)
		sub := fs.String("subscription", "", "Paddle subscription id (sub_...)")
		label := fs.String("label", "", "free-form label")
		if err := fs.Parse(rest); err != nil {
			return exitUsage
		}
		if !paddle.ValidSubscriptionID(*sub) {
			_, _ = fmt.Fprintln(stderr, "invalid --subscription: must match ^sub_[a-z0-9]{1,64}$")
			return exitUsage
		}
		run = func(ctx context.Context, keys *auth.SQLiteKeyStore) error {
			return create(ctx, keys, *sub, strings.TrimSpace(*label), stdout, stderr)
		}
	case "list":
		fs := newFlagSet("list", stderr)
		if err := fs.Parse(rest); err != nil {
			return exitUsage
		}
		run = func(ctx context.Context, keys *auth.SQLiteKeyStore) error { return list(ctx, keys, stdout) }
	case "revoke":
		fs := newFlagSet("revoke", stderr)
		id := fs.Int64("id", 0, "key id from list")
		if err := fs.Parse(rest); err != nil {
			return exitUsage
		}
		if *id <= 0 {
			_, _ = fmt.Fprintln(stderr, "invalid --id: must be a positive key id")
			return exitUsage
		}
		run = func(ctx context.Context, keys *auth.SQLiteKeyStore) error {
			if err := keys.Revoke(ctx, *id, time.Now()); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(stderr, "revoked key %d\n", *id)
			return nil
		}
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n%s", cmd, usage)
		return exitUsage
	}

	if err := withKeyStore(getenv, stderr, run); err != nil {
		_, _ = fmt.Fprintln(stderr, "error:", err)
		return exitFailure
	}
	return exitOK
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func withKeyStore(getenv func(string) string, stderr io.Writer, run func(context.Context, *auth.SQLiteKeyStore) error) error {
	ctx := context.Background()
	path := strings.TrimSpace(getenv("DB_PATH"))
	if path == "" {
		path = defaultDBPath
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve db path %q: %w", path, err)
	}
	_, _ = fmt.Fprintf(stderr, "database: %s\n", abs)
	db, err := sqlitedb.Open(abs)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if err := sqlitedb.Migrate(ctx, db, auth.Migrations); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return run(ctx, auth.NewSQLiteKeyStore(db))
}

func create(ctx context.Context, keys *auth.SQLiteKeyStore, sub, label string, stdout, stderr io.Writer) error {
	key, err := auth.Generate()
	if err != nil {
		return err
	}
	id, err := keys.Create(ctx, auth.NewKey{Hash: auth.Hash(key), Prefix: auth.Prefix(key), SubscriptionID: sub, Label: label}, time.Now())
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(stdout, key); err != nil {
		return fmt.Errorf("write key: %w", err)
	}
	_, _ = fmt.Fprintf(stderr, "created key %d (prefix %s) for %s; the key above is shown only once\n", id, auth.Prefix(key), sub)
	return nil
}

func list(ctx context.Context, keys *auth.SQLiteKeyStore, stdout io.Writer) error {
	records, err := keys.List(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tPREFIX\tSUBSCRIPTION\tLABEL\tCREATED\tREVOKED")
	for _, r := range records {
		revoked := "-"
		if r.RevokedAt != nil {
			revoked = r.RevokedAt.Format(time.RFC3339)
		}
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", r.ID, r.Prefix, r.SubscriptionID, r.Label, r.CreatedAt.Format(time.RFC3339), revoked)
	}
	return tw.Flush()
}
