package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/app"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
	awsprovider "github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud/aws"
	gcpprovider "github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud/gcp"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/config"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/mail"
	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/store"
)

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

// Why: without arguments the program is the server, as before; "subscription" is the operator CLI.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		if args[0] != "subscription" {
			_, _ = fmt.Fprintf(stderr, "unknown command %q\n%s", args[0], usage)
			return exitUsage
		}
		return runSubscription(args[1:], getenv, stdout, stderr)
	}
	if err := serve(getenv); err != nil {
		slog.Error("safeinfra stopped", "error", err)
		return exitFailure
	}
	return exitOK
}

func serve(getenv func(string) string) error {
	log := slog.Default()
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	db, err := store.Open(cfg.DatabasePath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = db.Close() }()
	if err := store.Migrate(context.Background(), db); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	clock := systemClock{}
	handler, err := app.New(cfg, db, app.Deps{
		Clock:        clock,
		Mailer:       newMailer(cfg, log),
		Providers:    map[string]cloud.Provider{cloud.ProviderAWS: awsprovider.NewProvider(nil)},
		GCP:          gcpprovider.NewProvider(nil),
		Subscription: app.NewSubscription(cfg, db, clock.Now, log),
	})
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:    cfg.Addr,
		Handler: handler,
		// Why: no global WriteTimeout, because it would cut MCP streaming responses.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	cleanupCtx, stopCleanup := context.WithCancel(context.Background())
	cleanupDone := make(chan struct{})
	go func() {
		defer close(cleanupDone)
		store.RunCleanup(cleanupCtx, db, clock.Now, time.Hour, log)
	}()

	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	serveErr := make(chan error, 1)
	go func() {
		log.Info("safeinfra listening", "addr", cfg.Addr, "env", cfg.Env)
		serveErr <- srv.ListenAndServe()
	}()

	var runErr error
	select {
	case <-signalCtx.Done():
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			runErr = err
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("shutdown", "error", err)
	}
	stopCleanup()
	<-cleanupDone
	return runErr
}

func newMailer(cfg config.Config, log *slog.Logger) mail.Sender {
	switch cfg.MailDriver {
	case "log":
		return mail.Log{Logger: log}
	case "resend":
		return mail.Resend{APIKey: cfg.Resend.APIKey, From: cfg.Resend.From}
	default:
		return mail.SMTP{Host: cfg.SMTP.Host, Port: cfg.SMTP.Port, Username: cfg.SMTP.Username, Password: cfg.SMTP.Password, From: cfg.SMTP.From}
	}
}
