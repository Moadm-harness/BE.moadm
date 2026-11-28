package httpserver

import (
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const MaxBodyBytes = 1 << 20

const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	idleTimeout       = 60 * time.Second
	maxHeaderBytes    = 64 << 10
)

var (
	bodyTooLarge = []byte(`{"error":"request body too large"}` + "\n")
	bodyInternal = []byte(`{"error":"internal error"}` + "\n")
	bodyHealthy  = []byte(`{"status":"ok"}` + "\n")
)

type Mount struct {
	Pattern string
	Handler http.Handler
}

// NewHandler serves GET /healthz without auth and every mount behind
// recover → body limit → cross-origin protection → authMW.
func NewHandler(logger *slog.Logger, authMW func(http.Handler) http.Handler, mounts ...Mount) http.Handler {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, bodyHealthy)
	})
	cop := http.NewCrossOriginProtection()
	for _, m := range mounts {
		h := m.Handler
		if authMW != nil {
			h = authMW(h)
		}
		mux.Handle(m.Pattern, limitBody(cop.Handler(h)))
	}
	return recoverer(logger, mux)
}

// NewMCPHandler wraps srv in a stateless Streamable HTTP handler that answers with application/json.
func NewMCPHandler(srv *mcp.Server, logger *slog.Logger) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		Logger:              logger,
		MaxRequestBodyBytes: MaxBodyBytes,
	})
}

// NewServer returns an http.Server with header, read and idle timeouts. WriteTimeout stays unset for streamed responses.
func NewServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
}

// Why: a declared oversized body is rejected before auth so it never triggers a Paddle call;
// MaxBytesReader still caps chunked bodies whose length is unknown.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > MaxBodyBytes {
			writeJSON(w, http.StatusRequestEntityTooLarge, bodyTooLarge)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

func recoverer(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(v)
			}
			logger.ErrorContext(r.Context(), "panic serving request",
				"method", r.Method, "path", r.URL.Path, "panic", v, "stack", string(debug.Stack()))
			writeJSON(w, http.StatusInternalServerError, bodyInternal)
		}()
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
