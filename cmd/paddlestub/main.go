package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
)

const (
	defaultAddr     = "127.0.0.1:8090"
	signingKeyEnv   = "MOADM_PADDLE_WEBHOOK_SECRET"
	shutdownTimeout = 5 * time.Second
	maxSignedBody   = 1 << 20
)

func main() {
	addr := flag.String("addr", defaultAddr, "loopback address to listen on")
	sign := flag.Bool("sign", false, "print the Paddle-Signature value for the body on stdin, signed with $"+signingKeyEnv)
	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	var err error
	if *sign {
		err = printSignature(os.Stdin, os.Stdout, os.Getenv(signingKeyEnv))
	} else {
		err = serve(*addr, logger)
	}
	if err != nil {
		logger.Error("paddlestub stopped", "error", err)
		os.Exit(1)
	}
}

func printSignature(in io.Reader, out io.Writer, secret string) error {
	if secret == "" {
		return fmt.Errorf("%s is empty", signingKeyEnv)
	}
	body, err := io.ReadAll(io.LimitReader(in, maxSignedBody+1))
	if err != nil {
		return fmt.Errorf("read body: %w", err)
	}
	if len(body) > maxSignedBody {
		return errors.New("body is larger than 1MB")
	}
	_, err = fmt.Fprintln(out, paddletest.Sign(secret, time.Now(), body))
	return err
}

// Why: the stub accepts any API key, so it must never be reachable from another machine.
func serve(addr string, logger *slog.Logger) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("bad -addr %q: %w", addr, err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("-addr %q is not a loopback address", addr)
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           paddletest.NewHandler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	logger.Info("paddle stub started", "addr", "http://"+addr)
	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
