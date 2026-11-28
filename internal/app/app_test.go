package app_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/paddle/paddletest"
	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

const providerJSON = `{
  "id": %q, "name": "Provider %s", "category": %q, "summary": "요약",
  "website": "https://%s.example.org", "pricing_summary": "가격", "free_tier": "무료",
  "pricing_as_of": "2026-11-01", "pricing_source_url": "https://%s.example.org/pricing", "korea_region": "없음",
  "pros": ["장점"], "cons": ["단점"], "features": ["기능"],
  "reviews": [{
    "source_type": "community_global", "source_name": "Reddit", "url": "https://reddit.com/r/%s/comments/1",
    "title": "title", "excerpt": "요약", "sentiment": "mixed", "topics": ["pricing"],
    "published_at": "2025-03-01", "verified_at": "2026-11-28"
  }]
}`

func providerFile(id, category string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(fmt.Sprintf(providerJSON, id, id, category, id, id, id))}
}

func validSeed() fstest.MapFS {
	return fstest.MapFS{
		"data/aws.json": providerFile("aws", "iaas"),
		"data/gcp.json": providerFile("gcp", "iaas"),
	}
}

func invalidSeed() fstest.MapFS {
	return fstest.MapFS{
		"data/aws.json": providerFile("aws", "foo"),
		"data/gcp.json": providerFile("gcp", "iaas"),
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func baseConfig(t *testing.T, dbPath string) app.Config {
	t.Helper()
	_, srv := paddletest.NewServer("pdl_test_key")
	t.Cleanup(srv.Close)
	return app.Config{
		Addr:            freeAddr(t),
		DBPath:          dbPath,
		PaddleAPIKey:    "pdl_test_key",
		PaddleEnv:       "sandbox",
		PaddleBaseURL:   srv.URL,
		AllowedPriceIDs: []string{"pri_allowed"},
	}
}

type running struct {
	cancel context.CancelFunc
	errCh  chan error
	logs   *syncBuffer
}

func start(t *testing.T, cfg app.Config, seedFS fstest.MapFS) *running {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{cancel: cancel, errCh: make(chan error, 1), logs: &syncBuffer{}}
	logger := slog.New(slog.NewTextHandler(r.logs, nil))
	go func() { r.errCh <- app.Run(ctx, cfg, logger, seedFS) }()
	t.Cleanup(cancel)
	waitHealthy(t, cfg.Addr, r.errCh)
	return r
}

func waitHealthy(t *testing.T, addr string, errCh chan error) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-errCh:
			t.Fatalf("Run returned before serving: %v", err)
		default:
		}
		resp, err := http.Get("http://" + addr + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("server at %s did not become healthy", addr)
}

func (r *running) stop(t *testing.T) {
	t.Helper()
	r.cancel()
	select {
	case err := <-r.errCh:
		if err != nil {
			t.Fatalf("Run after shutdown = %v, want nil", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

func runOnce(t *testing.T, cfg app.Config, seedFS fstest.MapFS) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	logs := &syncBuffer{}
	err := app.Run(ctx, cfg, slog.New(slog.NewTextHandler(logs, nil)), seedFS)
	return logs.String(), err
}

func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sqlitedb.Open(path)
	if err != nil || db == nil {
		t.Fatalf("sqlitedb.Open = %v, %v", db, err)
	}
	return db
}

func countProviders(t *testing.T, path string) int {
	t.Helper()
	db := openDB(t, path)
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM providers`).Scan(&n); err != nil {
		t.Fatalf("count providers: %v", err)
	}
	return n
}

func TestLoadConfig_EC23_RequiredPaddleSettings(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	failures := map[string]map[string]string{
		"missing api key":       {"PADDLE_ALLOWED_PRICE_IDS": "pri_a"},
		"missing price ids":     {"PADDLE_API_KEY": "k"},
		"price ids only commas": {"PADDLE_API_KEY": "k", "PADDLE_ALLOWED_PRICE_IDS": " , ,"},
	}
	for name, vars := range failures {
		t.Run(name, func(t *testing.T) {
			if _, err := app.LoadConfig(env(vars)); err == nil {
				t.Fatal("LoadConfig error = nil, want failure")
			}
		})
	}

	t.Run("price ids split and defaults", func(t *testing.T) {
		cfg, err := app.LoadConfig(env(map[string]string{"PADDLE_API_KEY": "k", "PADDLE_ALLOWED_PRICE_IDS": " pri_a, pri_b,,"}))
		if err != nil {
			t.Fatalf("LoadConfig: %v", err)
		}
		if !reflect.DeepEqual(cfg.AllowedPriceIDs, []string{"pri_a", "pri_b"}) {
			t.Errorf("AllowedPriceIDs = %v, want [pri_a pri_b]", cfg.AllowedPriceIDs)
		}
		if cfg.Addr != app.DefaultAddr || cfg.DBPath != app.DefaultDBPath {
			t.Errorf("defaults = %q %q, want %q %q", cfg.Addr, cfg.DBPath, app.DefaultAddr, app.DefaultDBPath)
		}
	})
}

func TestRun_EC24_ListenFailure(t *testing.T) {
	t.Run("port in use", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		cfg := baseConfig(t, filepath.Join(t.TempDir(), "moadm.db"))
		cfg.Addr = ln.Addr().String()
		logs, err := runOnce(t, cfg, validSeed())
		if err == nil {
			t.Fatal("Run error = nil, want listen failure")
		}
		if strings.Contains(logs, "listening") {
			t.Errorf("logs contain listening message on failure: %q", logs)
		}
	})
	t.Run("invalid addr", func(t *testing.T) {
		cfg := baseConfig(t, filepath.Join(t.TempDir(), "moadm.db"))
		cfg.Addr = "127.0.0.1:notaport"
		logs, err := runOnce(t, cfg, validSeed())
		if err == nil {
			t.Fatal("Run error = nil, want addr failure")
		}
		if strings.Contains(logs, "listening") {
			t.Errorf("logs contain listening message on failure: %q", logs)
		}
	})
}

func TestRun_EC25_DBParentDirectory(t *testing.T) {
	t.Run("missing parents are created", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "a", "b", "c", "moadm.db")
		r := start(t, baseConfig(t, path), validSeed())
		r.stop(t)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("db file not created: %v", err)
		}
	})
	t.Run("parent is a file", func(t *testing.T) {
		dir := t.TempDir()
		blocker := filepath.Join(dir, "blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatalf("write blocker: %v", err)
		}
		path := filepath.Join(blocker, "sub", "moadm.db")
		_, err := runOnce(t, baseConfig(t, path), validSeed())
		if err == nil {
			t.Fatal("Run error = nil, want directory creation failure")
		}
		if !strings.Contains(err.Error(), "blocker") {
			t.Errorf("error %q does not contain the path", err.Error())
		}
	})
}

func TestRun_EC07_InvalidSeedKeepsDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "moadm.db")
	r := start(t, baseConfig(t, path), validSeed())
	r.stop(t)
	before := countProviders(t, path)
	if before != 2 {
		t.Fatalf("providers after valid run = %d, want 2", before)
	}

	_, err := runOnce(t, baseConfig(t, path), invalidSeed())
	if err == nil {
		t.Fatal("Run with invalid seed error = nil, want failure")
	}
	if !strings.Contains(err.Error(), "aws.json") {
		t.Errorf("error %q does not contain file name", err.Error())
	}
	if after := countProviders(t, path); after != before {
		t.Errorf("providers after failed run = %d, want %d", after, before)
	}
}

func TestRun_EC33_SchemaNewerThanCode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "moadm.db")
	r := start(t, baseConfig(t, path), validSeed())
	r.stop(t)

	db := openDB(t, path)
	_, err := db.Exec(`INSERT OR REPLACE INTO schema_migrations (module, version) VALUES ('saasinfo', 999)`)
	_ = db.Close()
	if err != nil {
		t.Fatalf("bump schema version: %v", err)
	}

	if _, err := runOnce(t, baseConfig(t, path), validSeed()); err == nil {
		t.Fatal("Run error = nil, want failure for newer schema")
	}
}

func TestRun_EC34_DBPathWithSpecialCharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "my dir %20 #1 한글", "moadm db.db")
	r := start(t, baseConfig(t, path), validSeed())
	r.stop(t)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("db file not at exact path: %v", err)
	}
	if n := countProviders(t, path); n != 2 {
		t.Errorf("providers = %d, want 2", n)
	}
}

func TestRun_EC26_TwoInstancesSameDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "moadm.db")
	first := start(t, baseConfig(t, path), validSeed())
	first.stop(t)

	var wg sync.WaitGroup
	instances := make([]*running, 2)
	cfgs := []app.Config{baseConfig(t, path), baseConfig(t, path)}
	for i := range instances {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		instances[i] = &running{cancel: cancel, errCh: make(chan error, 1), logs: &syncBuffer{}}
		wg.Add(1)
		go func(i int, ctx context.Context) {
			defer wg.Done()
			logger := slog.New(slog.NewTextHandler(instances[i].logs, nil))
			instances[i].errCh <- app.Run(ctx, cfgs[i], logger, validSeed())
		}(i, ctx)
	}
	for i, r := range instances {
		waitHealthy(t, cfgs[i].Addr, r.errCh)
	}
	for _, r := range instances {
		r.cancel()
	}
	wg.Wait()
	for i, r := range instances {
		if err := <-r.errCh; err != nil {
			t.Errorf("instance %d Run = %v, want nil", i, err)
		}
	}
	if n := countProviders(t, path); n != 2 {
		t.Errorf("providers = %d, want 2", n)
	}
}
