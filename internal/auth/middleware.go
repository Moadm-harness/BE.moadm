package auth

import (
	"log/slog"
	"net/http"
)

func Middleware(keys KeyStore, verifier *Verifier, logger *slog.Logger) func(http.Handler) http.Handler {
	return nil
}
