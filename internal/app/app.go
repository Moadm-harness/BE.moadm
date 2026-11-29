package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/httpserver"
	"github.com/Moadm-harness/BE.moadm/internal/paddle"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/mcptool"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/seed"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/store"
	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

const shutdownTimeout = 10 * time.Second

// Run validates cfg and the seed, listens, prepares the database, then serves until ctx is done.
// It returns nil after a graceful shutdown and closes the database on every path.
func Run(ctx context.Context, cfg Config, logger *slog.Logger, seedFS fs.FS) error {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if err := cfg.validate(); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	paddleBase, err := cfg.paddleBaseURL()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if cfg.PaddleBaseURL != "" && cfg.PaddleEnv == PaddleEnvProduction {
		logger.Warn("PADDLE_BASE_URL overrides the production Paddle API")
	}

	providers, err := seed.Load(seedFS, time.Now())
	if err != nil {
		return fmt.Errorf("시드 로드 실패: %w", err)
	}

	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("%s 수신 대기 실패: %w", cfg.Addr, err)
	}
	defer func() { _ = ln.Close() }()

	dbPath, err := filepath.Abs(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("DB 경로 %q 해석 실패: %w", cfg.DBPath, err)
	}
	db, err := sqlitedb.Open(dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	logger.Info("database opened", "path", dbPath)

	if err := sqlitedb.Migrate(ctx, db, slices.Concat(store.Migrations, auth.Migrations)); err != nil {
		return fmt.Errorf("%s 마이그레이션 실패: %w", dbPath, err)
	}
	repo := store.New(db)
	if err := repo.ReplaceSeed(ctx, providers); err != nil {
		return fmt.Errorf("시드 교체 실패: %w", err)
	}
	logger.Info("seed loaded", "providers", len(providers))

	logger.Info("paddle configured", "env", cfg.PaddleEnv, "host", hostOf(paddleBase))
	verifier := auth.NewVerifier(auth.VerifierConfig{
		Fetcher:         paddle.NewClient(paddle.Config{APIKey: cfg.PaddleAPIKey, BaseURL: paddleBase}),
		AllowedPriceIDs: cfg.AllowedPriceIDs,
		Logger:          logger,
	})
	authMW := auth.Middleware(auth.NewSQLiteKeyStore(db), verifier, logger)
	mcpSrv := mcptool.NewServer(saasinfo.NewService(repo), logger)
	handler := httpserver.NewHandler(logger, authMW,
		httpserver.Mount{Pattern: "/mcp", Handler: httpserver.NewMCPHandler(mcpSrv, logger)})

	return serve(ctx, logger, httpserver.NewServer(cfg.Addr, handler), ln)
}

func serve(ctx context.Context, logger *slog.Logger, srv *http.Server, ln net.Listener) error {
	errCh := make(chan error, 1)
	logger.Info("listening", "addr", ln.Addr().String())
	go func() { errCh <- srv.Serve(ln) }()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("서버 실행 실패: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Warn("graceful shutdown timed out; closing connections", "error", err)
		_ = srv.Close()
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("서버 실행 실패: %w", err)
	}
	return nil
}
