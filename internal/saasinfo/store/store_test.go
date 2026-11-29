package store_test

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/store"
)

var _ saasinfo.Repository = (*store.Store)(nil)

func openAt(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := app.OpenDatabase(context.Background(), path, app.EmbeddedMigrations())
	if err != nil || db == nil {
		t.Fatalf("app.OpenDatabase = %v, %v", db, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func openMigrated(t *testing.T) *sql.DB {
	t.Helper()
	return openAt(t, filepath.Join(t.TempDir(), "store db", "moadm.db"))
}

func newStore(t *testing.T, db *sql.DB) *store.Store {
	t.Helper()
	s := store.New(db)
	if s == nil {
		t.Fatal("store.New returned nil")
	}
	return s
}

func rev(providerID, title string, topics ...string) saasinfo.Review {
	return saasinfo.Review{
		ProviderID:  providerID,
		SourceType:  saasinfo.SourceCommunityGlobal,
		SourceName:  "Reddit",
		URL:         "https://reddit.com/r/" + providerID + "/" + strings.NewReplacer(" ", "-", "%", "pct", "\\", "bs").Replace(title),
		Title:       title,
		Excerpt:     "요약",
		Sentiment:   saasinfo.SentimentMixed,
		Topics:      topics,
		PublishedAt: "2025-03-01",
		VerifiedAt:  "2026-11-28",
	}
}

func provider(id string, category saasinfo.Category, reviews ...saasinfo.Review) saasinfo.Provider {
	return saasinfo.Provider{
		ID:               id,
		Name:             strings.ToUpper(id),
		Category:         category,
		Summary:          "요약",
		Website:          "https://" + id + ".example.org",
		PricingSummary:   "가격",
		FreeTier:         "무료",
		PricingAsOf:      "2026-11-01",
		PricingSourceURL: "https://" + id + ".example.org/pricing",
		KoreaRegion:      "없음",
		Pros:             []string{"장점1", "장점2"},
		Cons:             []string{"단점"},
		Features:         []string{"기능"},
		Reviews:          reviews,
	}
}

func seedSet() []saasinfo.Provider {
	return []saasinfo.Provider{
		provider("aws", saasinfo.CategoryIaaS, rev("aws", "pricing one", "cost"), rev("aws", "pricing two", "cost")),
		provider("railway", saasinfo.CategoryPaaS, rev("railway", "deploys", "dx")),
	}
}

func count(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

type counts struct{ providers, points, reviews int }

func tableCounts(t *testing.T, db *sql.DB) counts {
	t.Helper()
	return counts{count(t, db, "providers"), count(t, db, "provider_points"), count(t, db, "reviews")}
}

func insertAccountData(t *testing.T, db *sql.DB) {
	t.Helper()
	const id = "00000000-0000-4000-8000-000000000001"
	const at = "2026-01-01T00:00:00.000Z"
	stmts := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO accounts (id, email, password_hash, created_at) VALUES (?, ?, ?, ?)`, []any{id, "keep@example.com", "hash", at}},
		{`INSERT INTO kits (id, account_id, name, tool, survey_version, answers_json, composition_json, version, created_at, updated_at)
			VALUES (?, ?, 'kit', 'claude', 'v1', '{}', '{}', 1, ?, ?)`, []any{"00000000-0000-4000-8000-000000000002", id, at, at}},
		{`INSERT INTO account_keys (account_id, key_hash, key_ciphertext, key_prefix, created_at) VALUES (?, 'h', x'00', 'mk_AAAA', ?)`, []any{id, at}},
		{`INSERT INTO account_subscriptions (account_id, subscription_id, created_at, updated_at) VALUES (?, 'sub_x', ?, ?)`, []any{id, at, at}},
	}
	for _, st := range stmts {
		if _, err := db.ExecContext(context.Background(), st.query, st.args...); err != nil {
			t.Fatalf("insert account data: %v", err)
		}
	}
}

func TestStore_ReplaceSeed_AC07_IdempotentAndKeepsAccountData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "moadm.db")
	insertAccountData(t, openAt(t, path))

	want := counts{providers: 2, points: 8, reviews: 3}
	var db *sql.DB
	for i := 0; i < 2; i++ {
		db = openAt(t, path)
		if err := store.New(db).ReplaceSeed(ctx, seedSet()); err != nil {
			t.Fatalf("ReplaceSeed #%d: %v", i+1, err)
		}
		if got := tableCounts(t, db); got != want {
			t.Fatalf("counts after run #%d = %+v, want %+v", i+1, got, want)
		}
	}
	s := newStore(t, db)

	changed := seedSet()
	changed[0].Name = "Amazon Web Services"
	changed[0].Reviews = changed[0].Reviews[:1]
	if err := s.ReplaceSeed(ctx, changed); err != nil {
		t.Fatalf("ReplaceSeed changed: %v", err)
	}
	got, err := s.Get(ctx, "aws")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Name != "Amazon Web Services" || len(got.Reviews) != 1 {
		t.Errorf("aws = name %q reviews %d, want new name and 1 review", got.Name, len(got.Reviews))
	}

	for _, table := range []string{"accounts", "kits", "account_keys", "account_subscriptions"} {
		if n := count(t, db, table); n != 1 {
			t.Errorf("%s rows after reseed = %d, want 1 preserved", table, n)
		}
	}
}

func TestStore_ReplaceSeed_EC14_RollbackOnFailure(t *testing.T) {
	ctx := context.Background()
	db := openMigrated(t)
	s := newStore(t, db)
	if err := s.ReplaceSeed(ctx, seedSet()); err != nil {
		t.Fatalf("ReplaceSeed: %v", err)
	}
	before := tableCounts(t, db)

	broken := seedSet()
	broken[0].Name = "changed"
	broken[1].Category = "foo"
	if err := s.ReplaceSeed(ctx, broken); err == nil {
		t.Fatal("ReplaceSeed with CHECK violation error = nil, want error")
	}

	if after := tableCounts(t, db); after != before {
		t.Errorf("counts after failed reseed = %+v, want %+v", after, before)
	}
	got, err := s.Get(ctx, "aws")
	if err != nil || got.Name != "AWS" {
		t.Errorf("aws after rollback = %q, %v; want original name", got.Name, err)
	}
}

func TestStore_Search_EC09_LiteralWildcards(t *testing.T) {
	ctx := context.Background()
	db := openMigrated(t)
	s := newStore(t, db)
	seed := []saasinfo.Provider{provider("aws", saasinfo.CategoryIaaS,
		rev("aws", "100% uptime", "uptime"),
		rev("aws", "1000 uptime", "uptime"),
		rev("aws", "a_b test", "dx"),
		rev("aws", "axb test", "dx"),
		rev("aws", `back\slash`, "dx"),
		rev("aws", "backslash plain", "dx"),
	)}
	if err := s.ReplaceSeed(ctx, seed); err != nil {
		t.Fatalf("ReplaceSeed: %v", err)
	}

	cases := map[string][]string{
		"100%": {"100% uptime"},
		"a_b":  {"a_b test"},
		`\`:    {`back\slash`},
	}
	for query, want := range cases {
		t.Run(query, func(t *testing.T) {
			got, err := s.Search(ctx, saasinfo.ReviewFilter{Query: query})
			if err != nil {
				t.Fatalf("Search(%q): %v", query, err)
			}
			titles := make([]string, 0, len(got))
			for _, r := range got {
				titles = append(titles, r.Title)
			}
			if !reflect.DeepEqual(titles, want) {
				t.Errorf("Search(%q) = %v, want %v", query, titles, want)
			}
		})
	}
}

func TestMigrations_EnumMatchesCheck(t *testing.T) {
	data, err := fs.ReadFile(app.EmbeddedMigrations(), "0002_saasinfo.sql")
	if err != nil {
		t.Fatalf("read 0002_saasinfo.sql: %v", err)
	}
	ddl := string(data)
	var values []string
	for _, v := range saasinfo.Categories {
		values = append(values, string(v))
	}
	for _, v := range saasinfo.SourceTypes {
		values = append(values, string(v))
	}
	for _, v := range saasinfo.Sentiments {
		values = append(values, string(v))
	}
	for _, v := range saasinfo.PointKinds {
		values = append(values, string(v))
	}
	for _, v := range values {
		if !strings.Contains(ddl, "'"+v+"'") {
			t.Errorf("migration DDL has no CHECK value %q", v)
		}
	}
}
