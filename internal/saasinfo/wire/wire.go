package wire

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/mcptool"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/store"
)

// MaxBodyBytes matches the server-wide body limit.
const MaxBodyBytes = 64 << 10

// Config holds what the endpoint needs. Providers must already be validated by seed.Load.
type Config struct {
	Providers []saasinfo.Provider
	Logger    *slog.Logger
}

// NewMCPHandler replaces the seed rows in db and returns the MCP handler.
// Why: the subscription check lives in the router (RequireEntitlement), so /mcp and the kit APIs share one decision.
// The caller must put account key authentication and the subscription check in front of it.
func NewMCPHandler(ctx context.Context, db *sql.DB, cfg Config) (http.Handler, error) {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	repo := store.New(db)
	if err := repo.ReplaceSeed(ctx, cfg.Providers); err != nil {
		return nil, fmt.Errorf("시드 교체 실패: %w", err)
	}
	srv := mcptool.NewServer(saasinfo.NewService(repo), logger)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		Logger:              logger,
		MaxRequestBodyBytes: MaxBodyBytes,
	})
	return h, nil
}
