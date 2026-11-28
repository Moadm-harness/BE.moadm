package mcptool

import (
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
)

const ServerName = "saas-info"

func NewServer(svc *saasinfo.Service, logger *slog.Logger) *mcp.Server {
	return nil
}
