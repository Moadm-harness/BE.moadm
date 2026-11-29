package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey/catalog"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/seed"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/wire"
)

const shutdownTimeout = 15 * time.Second

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	fileEnv, err := app.ReadEnvFile(filepath.Join("secret", ".env"))
	if err != nil {
		return err
	}
	cfg, err := app.LoadConfig(app.EnvLookup(fileEnv))
	if err != nil {
		return err
	}
	for _, name := range cfg.IgnoredSettings {
		logger.Warn("ignored setting; it was removed, set MOADM_PADDLE_PRICE_ID_MONTHLY and MOADM_PADDLE_PRICE_ID_YEARLY instead (they also turn /mcp on)", "name", name)
	}
	if cfg.PlainHTTPOutsideLocalhost() {
		logger.Warn("MOADM_PUBLIC_BASE_URL uses plain http for a non-localhost host; connection commands will send account keys unencrypted")
	}
	if !cfg.MarketplacePaymentEnabled() {
		logger.Info("marketplace payments disabled; paid purchases and the Paddle webhook answer 503 until MOADM_PADDLE_API_KEY and MOADM_PADDLE_WEBHOOK_SECRET are set")
	}
	s, err := catalog.Load()
	if err != nil {
		return err
	}
	// Why: the seed is validated before the database is opened, so a bad seed never touches the DB.
	var providers []saasinfo.Provider
	if cfg.SaaSInfoEnabled() {
		if providers, err = seed.Load(seed.FS, time.Now()); err != nil {
			return fmt.Errorf("load saas info seed: %w", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	opts := app.Options{
		Survey:       s,
		Logger:       logger,
		MigrationsFS: app.EmbeddedMigrations(),
	}
	db, err := app.OpenDatabase(ctx, cfg.DBPath, opts.MigrationsFS)
	if err != nil {
		return err
	}
	defer func() {
		if err := db.Close(); err != nil {
			logger.Error("close database", "error", err)
		}
	}()

	if err := mountSaaSInfo(ctx, cfg, db, providers, logger, &opts); err != nil {
		return err
	}
	if !cfg.SubscriptionEnabled() {
		logger.Info("subscription disabled; subscription APIs answer 503 and kit APIs skip the subscription check until MOADM_PADDLE_PRICE_ID_MONTHLY and MOADM_PADDLE_PRICE_ID_YEARLY are set")
	}

	srv := &http.Server{
		Addr:              ":" + strconv.Itoa(cfg.Port),
		Handler:           app.NewHandler(cfg, db, opts),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	logger.Info("server started", "port", cfg.Port)

	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve http: %w", err)
	case <-ctx.Done():
	}
	stop()
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown http: %w", err)
	}
	return nil
}

func mountSaaSInfo(ctx context.Context, cfg app.Config, db *sql.DB, providers []saasinfo.Provider, logger *slog.Logger, opts *app.Options) error {
	if !cfg.SaaSInfoEnabled() {
		logger.Info("saas info disabled; /mcp answers 503 until the subscription settings (Paddle API key, webhook secret, price IDs) are set")
		return nil
	}
	if cfg.PaddleBaseURL != "" && cfg.PaddleEnv == app.PaddleEnvProduction {
		logger.Warn("MOADM_PADDLE_BASE_URL overrides the production Paddle API")
	}
	h, err := wire.NewMCPHandler(ctx, db, wire.Config{
		Providers: providers,
		Logger:    logger,
	})
	if err != nil {
		return err
	}
	opts.MCP = h
	logger.Info("saas info enabled", "providers", len(providers), "config", cfg)
	return nil
}
