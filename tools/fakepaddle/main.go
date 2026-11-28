package main

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/paddle/paddletest"
)

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func main() {
	if err := run(os.Args[1:]); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "fakepaddle:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("fakepaddle", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8090", "listen address")
	key := fs.String("key", os.Getenv("FAKE_PADDLE_API_KEY"), "API key the fake accepts (default $FAKE_PADDLE_API_KEY)")
	var subs, codes listFlag
	fs.Var(&subs, "sub", "subscription as id=status:price1,price2 (repeatable)")
	fs.Var(&codes, "code", "forced response as id=httpStatus (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *key == "" {
		return errors.New("-key or FAKE_PADDLE_API_KEY is required")
	}

	fake := paddletest.New(*key)
	for _, s := range subs {
		id, rest, ok := strings.Cut(s, "=")
		status, prices, _ := strings.Cut(rest, ":")
		if !ok || id == "" || status == "" {
			return fmt.Errorf("invalid -sub %q, want id=status:price1,price2", s)
		}
		var priceIDs []string
		if prices != "" {
			priceIDs = strings.Split(prices, ",")
		}
		fake.SetSubscription(id, status, priceIDs...)
	}
	for _, c := range codes {
		id, raw, ok := strings.Cut(c, "=")
		code, err := strconv.Atoi(raw)
		if !ok || id == "" || err != nil {
			return fmt.Errorf("invalid -code %q, want id=httpStatus", c)
		}
		fake.SetResponseCode(id, code)
	}

	srv := &http.Server{Addr: *addr, Handler: fake, ReadHeaderTimeout: 10 * time.Second}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	slog.Info("fake paddle serving", "addr", *addr)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case <-sig:
		return srv.Close()
	}
}
