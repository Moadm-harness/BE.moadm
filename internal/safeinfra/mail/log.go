package mail

import (
	"context"
	"log/slog"
)

// Log writes mail to a logger instead of sending it. Config allows it only in the dev environment.
type Log struct {
	Logger *slog.Logger
}

// Send writes msg, including its body, to the logger.
func (l Log) Send(_ context.Context, msg Message) error {
	l.Logger.Info("mail (log driver)", "to", msg.To, "subject", msg.Subject, "body", msg.Body)
	return nil
}
