package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/auth"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
	"github.com/Moadm-harness/BE.moadm/internal/saasinfo/store"
	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

var _ saasinfo.Repository = (*store.Store)(nil)

func openMigrated(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sqlitedb.Open(filepath.Join(t.TempDir(), "store db", "moadm.db"))
	if err != nil || db == nil {
		t.Fatalf("sqlitedb.Open = %v, %v", db, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	migrate(t, db)
	return db
}

func migrate(t *testing.T, db *sql.DB) {
	t.Helper()
	all := append(append([]sqlitedb.Migration{}, store.Migrations...), auth.Migrations...)
	if err := sqlitedb.Migrate(context.Background(), db, all); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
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

func TestStore_ReplaceSeed_AC07_IdempotentAndKeepsAPIKeys(t *testing.T) {
	ctx := context.Background()
	db := openMigrated(t)
	s := newStore(t, db)
	keys := auth.NewSQLiteKeyStore(db)
	hash := strings.Repeat("a", 64)
	if _, err := keys.Create(ctx, auth.NewKey{Hash: hash, Prefix: "mk_AAAAA", SubscriptionID: "sub_x", Label: "a"}, time.Now()); err != nil {
		t.Fatalf("create key: %v", err)
	}

	want := counts{providers: 2, points: 8, reviews: 3}
	for i := 0; i < 2; i++ {
		migrate(t, db)
		if err := s.ReplaceSeed(ctx, seedSet()); err != nil {
			t.Fatalf("ReplaceSeed #%d: %v", i+1, err)
		}
		if got := tableCounts(t, db); got != want {
			t.Fatalf("counts after run #%d = %+v, want %+v", i+1, got, want)
		}
	}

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

	if sub, err := keys.SubscriptionForKey(ctx, hash); err != nil || sub != "sub_x" {
		t.Errorf("api key after reseed = %q, %v; want sub_x preserved", sub, err)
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
	var ddl strings.Builder
	for _, m := range store.Migrations {
		ddl.WriteString(m.SQL)
	}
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
		if !strings.Contains(ddl.String(), "'"+v+"'") {
			t.Errorf("migration DDL has no CHECK value %q", v)
		}
	}
}
