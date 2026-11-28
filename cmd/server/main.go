package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey/catalog"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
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
	if cfg.PlainHTTPOutsideLocalhost() {
		logger.Warn("MOADM_PUBLIC_BASE_URL uses plain http for a non-localhost host; connection commands will send account keys unencrypted")
	}
	s, err := catalog.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	opts := app.Options{
		Survey:          s,
		Clock:           clock.System{},
		BcryptCost:      app.DefaultBcryptCost,
		HashLimiter:     hash.NewLimiter(runtime.NumCPU()),
		HashWaitTimeout: app.DefaultHashWaitTimeout,
		Rand:            rand.Reader,
		Logger:          logger,
		MigrationsFS:    app.EmbeddedMigrations(),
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
