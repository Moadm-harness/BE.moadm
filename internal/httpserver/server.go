package httpserver

import (
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const MaxBodyBytes = 1 << 20

type Mount struct {
	Pattern string
	Handler http.Handler
}

func NewHandler(logger *slog.Logger, authMW func(http.Handler) http.Handler, mounts ...Mount) http.Handler {
	return nil
}

func NewMCPHandler(srv *mcp.Server, logger *slog.Logger) http.Handler {
	return nil
}

func NewServer(addr string, h http.Handler) *http.Server {
	return nil
}
