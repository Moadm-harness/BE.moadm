package store

import (
	"context"
	"database/sql"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/mcpserver"
)

// Audit implements mcpserver.AuditRecorder.
type Audit struct {
	db *sql.DB
}

var _ mcpserver.AuditRecorder = (*Audit)(nil)

// NewAudit returns an Audit backed by db.
func NewAudit(db *sql.DB) *Audit {
	return &Audit{db: db}
}

// Record stores one audit entry. An empty ErrorCode is stored as NULL.
func (s *Audit) Record(ctx context.Context, e mcpserver.AuditEntry) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_logs (user_id, tool_name, credential_alias, arguments, created_at, outcome, error_code)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.UserID, e.ToolName, e.CredentialAlias, e.Arguments, e.CreatedAt.Unix(), e.Outcome,
		sql.NullString{String: e.ErrorCode, Valid: e.ErrorCode != ""})
	return err
}
