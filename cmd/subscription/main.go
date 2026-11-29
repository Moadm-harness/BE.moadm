package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/repository"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
	usage       = `usage:
  subscription list
  subscription backfill [--dry-run]
environment: MOADM_DB_PATH (default ./data/moadm.db), also read from secret/.env
backfill also needs MOADM_PADDLE_API_KEY, MOADM_PADDLE_PRICE_ID_MONTHLY and MOADM_PADDLE_PRICE_ID_YEARLY
(and MOADM_PADDLE_ENV / MOADM_PADDLE_BASE_URL when they differ from the defaults)
`
)

// newGateway is replaced in tests so backfill runs without the Paddle API.
var newGateway = func(apiKey, baseURL string) (usecase.PaddleGateway, error) {
	return paddle.NewGateway(apiKey, baseURL)
}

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
	db   *sql.DB
	subs *auth.SQLiteSubscriptionStore
}

func runCLI(args []string, stdout, stderr io.Writer, lookup func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	cmd, ok := parse(args[0], args[1:], stdout, stderr, lookup)
	if !ok {
		return exitUsage
	}
	if err := withDeps(lookup, stderr, cmd); err != nil {
		_, _ = fmt.Fprintln(stderr, "error:", err)
		return exitFailure
	}
	return exitOK
}

func parse(name string, rest []string, stdout, stderr io.Writer, lookup func(string) (string, bool)) (command, bool) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	switch name {
	case "list":
		if !parseFlags(fs, rest, stderr) {
			return nil, false
		}
		return func(ctx context.Context, d deps) error { return list(ctx, d.subs, stdout) }, true
	case "backfill":
		dryRun := fs.Bool("dry-run", false, "check Paddle and the prices without writing")
		if !parseFlags(fs, rest, stderr) {
			return nil, false
		}
		return func(ctx context.Context, d deps) error { return backfill(ctx, d, lookup, *dryRun, stdout) }, true
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n%s", name, usage)
		return nil, false
	}
}

// parseFlags rejects a stray word such as `backfill dry-run`: flag stops at the first non-flag argument,
// so without this check a mistyped dry run would silently write.
func parseFlags(fs *flag.FlagSet, args []string, stderr io.Writer) bool {
	if fs.Parse(args) != nil {
		return false
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "unexpected argument %q\n%s", fs.Arg(0), usage)
		return false
	}
	return true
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
	return run(ctx, deps{db: db, subs: auth.NewSQLiteSubscriptionStore(db)})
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

// backfill copies every legacy account_subscriptions link into the subscriptions table.
// Why: /mcp now reads subscriptions, so an account linked only by the old CLI loses access until it is copied.
// It is safe to run again: the Paddle updated_at is the version, so a repeated or older state changes nothing.
func backfill(ctx context.Context, d deps, lookup func(string) (string, bool), dryRun bool, stdout io.Writer) error {
	cfg, err := app.LoadPaddleAPIConfig(lookup)
	if err != nil {
		return err
	}
	gw, err := newGateway(cfg.PaddleAPIKey, cfg.PaddleAPIBaseURL())
	if err != nil {
		return err
	}
	links, err := d.subs.List(ctx)
	if err != nil {
		return err
	}
	catalog := subscription.NewCatalog(cfg.PaddlePriceIDMonthly, cfg.PaddlePriceIDYearly)
	uc := usecase.NewSubscriptionUsecase(repository.NewSubscriptionRepository(d.db), gw, catalog, clock.System{}, rand.Reader)

	failed := 0
	for _, l := range links {
		var outcome string
		var err error
		if dryRun {
			outcome, err = checkOne(ctx, gw, cfg, l.SubscriptionID)
		} else {
			outcome, err = applyOne(ctx, uc, l)
		}
		if err != nil {
			failed++
			_, _ = fmt.Fprintf(stdout, "FAIL  %s  %s  %v\n", l.Email, l.SubscriptionID, err)
			continue
		}
		_, _ = fmt.Fprintf(stdout, "OK    %s  %s  %s\n", l.Email, l.SubscriptionID, outcome)
	}
	suffix := ""
	if dryRun {
		suffix = " (dry run, nothing written)"
	}
	_, _ = fmt.Fprintf(stdout, "total %d, failed %d%s\n", len(links), failed, suffix)
	if failed > 0 {
		return fmt.Errorf("%d개 구독을 옮기지 못했습니다", failed)
	}
	return nil
}

func applyOne(ctx context.Context, uc *usecase.SubscriptionUsecase, l auth.SubscriptionLink) (string, error) {
	result, err := uc.Backfill(ctx, l.AccountID, l.SubscriptionID)
	if err != nil {
		return "", err
	}
	// Why: processed and stale both mean subscriptions already holds this or a newer state; anything else was not stored.
	if result != subscription.ResultProcessed && result != subscription.ResultStale {
		return "", fmt.Errorf("저장되지 않았습니다 (결과 %s). price가 MOADM_PADDLE_PRICE_ID_*에 없는지 확인하십시오", result)
	}
	return string(result), nil
}

func checkOne(ctx context.Context, gw usecase.PaddleGateway, cfg app.Config, subscriptionID string) (string, error) {
	snap, err := gw.GetSubscription(ctx, subscriptionID)
	if err != nil {
		return "", err
	}
	known := slices.ContainsFunc(snap.PriceIDs, func(id string) bool {
		return id == cfg.PaddlePriceIDMonthly || id == cfg.PaddlePriceIDYearly
	})
	if !known {
		return "", fmt.Errorf("Paddle 상태 %s의 price %v가 MOADM_PADDLE_PRICE_ID_*에 없습니다", snap.Status, snap.PriceIDs)
	}
	return "would apply, paddle status " + snap.Status, nil
}
