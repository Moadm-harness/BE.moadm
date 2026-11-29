package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/platform/paddle/paddletest"
)

const (
	defaultAddr   = "127.0.0.1:8090"
	signingKeyEnv = "MOADM_PADDLE_WEBHOOK_SECRET"
	maxSignedBody = 1 << 20
)

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "fakepaddle:", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("fakepaddle", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "loopback listen address")
	key := fs.String("key", os.Getenv("FAKE_PADDLE_API_KEY"), "API key the fake accepts (default $FAKE_PADDLE_API_KEY)")
	sign := fs.Bool("sign", false, "print the Paddle-Signature value for the body on stdin, signed with $"+signingKeyEnv)
	var subs, codes listFlag
	fs.Var(&subs, "sub", "subscription as id=status:price1,price2 (repeatable)")
	fs.Var(&codes, "code", "forced response as id=httpStatus (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *sign {
		return printSignature(stdin, stdout, os.Getenv(signingKeyEnv))
	}
	if err := checkLoopback(*addr); err != nil {
		return err
	}
	if *key == "" {
		return errors.New("-key 또는 FAKE_PADDLE_API_KEY 가 필요합니다")
	}

	fake := paddletest.New(*key)
	for _, s := range subs {
		id, rest, ok := strings.Cut(s, "=")
		status, prices, _ := strings.Cut(rest, ":")
		if !ok || id == "" || status == "" {
			return fmt.Errorf("잘못된 -sub %q, 형식: id=status:price1,price2", s)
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
			return fmt.Errorf("잘못된 -code %q, 형식: id=httpStatus", c)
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

func printSignature(in io.Reader, out io.Writer, secret string) error {
	if secret == "" {
		return fmt.Errorf("%s 가 비어 있습니다", signingKeyEnv)
	}
	body, err := io.ReadAll(io.LimitReader(in, maxSignedBody+1))
	if err != nil {
		return fmt.Errorf("본문 읽기 실패: %w", err)
	}
	if len(body) > maxSignedBody {
		return errors.New("본문이 1MB보다 큽니다")
	}
	_, err = fmt.Fprintln(out, paddletest.Sign(secret, time.Now(), body))
	return err
}

// Why: the fake answers with whatever subscriptions and transactions it is told to, so no other machine may reach it.
func checkLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("잘못된 -addr %q: %w", addr, err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("-addr %q 는 loopback 주소가 아닙니다", addr)
	}
	return nil
}
