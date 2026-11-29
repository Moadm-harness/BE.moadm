package mcpserver

import (
	"context"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

// CredentialLookup finds a user's credential by alias without decrypting it.
type CredentialLookup interface {
	Lookup(ctx context.Context, userID, alias string) (cloud.Ref, error)
}

// CredentialDecrypter decrypts a credential found by Lookup.
type CredentialDecrypter interface {
	Decrypt(ctx context.Context, ref cloud.Ref) (cloud.Credentials, error)
}

// AuditEntry is one blocked critical tool call.
type AuditEntry struct {
	UserID          string
	ToolName        string
	CredentialAlias string
	Arguments       string
	CreatedAt       time.Time
}

// AuditRecorder stores blocked critical tool calls.
type AuditRecorder interface {
	Record(ctx context.Context, entry AuditEntry) error
}
