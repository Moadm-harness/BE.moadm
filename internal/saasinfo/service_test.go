package saasinfo_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
)

type fakeRepo struct {
	providers []saasinfo.Provider
	lastQuery saasinfo.ReviewFilter
}

func (f *fakeRepo) List(_ context.Context, category saasinfo.Category) ([]saasinfo.Provider, error) {
	var out []saasinfo.Provider
	for i := len(f.providers) - 1; i >= 0; i-- {
		p := f.providers[i]
		if category == "" || p.Category == category {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeRepo) Get(_ context.Context, id string) (saasinfo.Provider, error) {
	for _, p := range f.providers {
		if p.ID == id {
			return p, nil
		}
	}
	return saasinfo.Provider{}, saasinfo.ErrNotFound
}

func (f *fakeRepo) GetMany(_ context.Context, ids []string) ([]saasinfo.Provider, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []saasinfo.Provider
	for i := len(f.providers) - 1; i >= 0; i-- {
		if want[f.providers[i].ID] {
			out = append(out, f.providers[i])
		}
	}
	return out, nil
}

func (f *fakeRepo) Search(_ context.Context, filter saasinfo.ReviewFilter) ([]saasinfo.Review, error) {
	f.lastQuery = filter
	q := strings.ToLower(filter.Query)
	allowed := map[string]bool{}
	for _, id := range filter.ProviderIDs {
		allowed[id] = true
	}
	var out []saasinfo.Review
	for _, p := range f.providers {
		if len(allowed) > 0 && !allowed[p.ID] {
			continue
		}
		for _, r := range p.Reviews {
			if filter.SourceType != "" && r.SourceType != filter.SourceType {
				continue
			}
			hay := strings.ToLower(r.Title + "\n" + r.Excerpt + "\n" + strings.Join(r.Topics, " "))
			if strings.Contains(hay, q) {
				out = append(out, r)
			}
		}
	}
	return out, nil
}

var fixtureIDs = []struct {
	id       string
	category saasinfo.Category
}{
	{"railway", saasinfo.CategoryPaaS},
	{"gcp", saasinfo.CategoryIaaS},
	{"aws", saasinfo.CategoryIaaS},
	{"azure", saasinfo.CategoryIaaS},
	{"ncloud", saasinfo.CategoryIaaS},
	{"nhncloud", saasinfo.CategoryIaaS},
	{"cloudflare", saasinfo.CategoryEdge},
	{"vercel", saasinfo.CategoryPaaS},
	{"flyio", saasinfo.CategoryPaaS},
	{"render", saasinfo.CategoryPaaS},
	{"supabase", saasinfo.CategoryBaaS},
}

func review(providerID, title, published string, sentiment saasinfo.Sentiment, source saasinfo.SourceType, topics ...string) saasinfo.Review {
	return saasinfo.Review{
		ProviderID:  providerID,
		SourceType:  source,
		SourceName:  "src",
		URL:         "https://example.org/" + providerID + "/" + strings.ReplaceAll(title, " ", "-"),
		Title:       title,
		Excerpt:     "요약 " + title,
		Sentiment:   sentiment,
		Topics:      topics,
		PublishedAt: published,
		VerifiedAt:  "2026-11-29",
	}
}

func fixtureProviders() []saasinfo.Provider {
	reviews := map[string][]saasinfo.Review{
		"railway": {
			review("railway", "Railway deploys", "2025-03-01", saasinfo.SentimentPositive, saasinfo.SourceCommunityGlobal, "pricing"),
			review("railway", "Great DX", "2025-01-01", saasinfo.SentimentPositive, saasinfo.SourceBlog, "dx"),
		},
		"gcp": {
			review("gcp", "GCP pricing calculator", "2025-05-01", saasinfo.SentimentPositive, saasinfo.SourceReviewSite, "cost"),
			review("gcp", "GCS latency", "2025-02-01", saasinfo.SentimentNegative, saasinfo.SourceCommunityKR, "gcs"),
			review("gcp", "Mixed feelings", "2025-02-02", saasinfo.SentimentMixed, saasinfo.SourceBlog, "dx"),
		},
		"aws": {
			review("aws", "AWS pricing is complex", "2025-03-01", saasinfo.SentimentNegative, saasinfo.SourceCommunityGlobal, "cost"),
			review("aws", "Second pricing thread", "2025-03-01", saasinfo.SentimentMixed, saasinfo.SourceBlog, "cost"),
			review("aws", "Reliable", "2024-12-15", saasinfo.SentimentPositive, saasinfo.SourceReviewSite, "uptime"),
		},
		"vercel": {
			review("vercel", "Pricing changes", "2025-05-01", saasinfo.SentimentMixed, saasinfo.SourceCommunityGlobal, "cost"),
		},
	}
	var out []saasinfo.Provider
	for _, f := range fixtureIDs {
		out = append(out, saasinfo.Provider{
			ID:               f.id,
			Name:             strings.ToUpper(f.id),
			Category:         f.category,
			Summary:          f.id + " 요약",
			Website:          "https://" + f.id + ".example.org",
			PricingSummary:   "가격",
			FreeTier:         "무료",
			PricingAsOf:      "2026-11-01",
			PricingSourceURL: "https://" + f.id + ".example.org/pricing",
			KoreaRegion:      "없음",
			Pros:             []string{"장점"},
			Cons:             []string{"단점"},
			Features:         []string{"기능"},
			Reviews:          reviews[f.id],
		})
	}
	return out
}

func newService() (*saasinfo.Service, *fakeRepo) {
	repo := &fakeRepo{providers: fixtureProviders()}
	return saasinfo.NewService(repo), repo
}

func ids(ps []saasinfo.Provider) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.ID)
	}
	return out
}

func requireInvalid(t *testing.T, err error, wantSubstr ...string) {
	t.Helper()
	if !errors.Is(err, saasinfo.ErrInvalidArgument) {
		t.Fatalf("error = %v, want ErrInvalidArgument", err)
	}
	for _, s := range wantSubstr {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q does not contain %q", err.Error(), s)
		}
	}
}

func requireNotFound(t *testing.T, err error, wantSubstr ...string) {
	t.Helper()
	if !errors.Is(err, saasinfo.ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
	for _, s := range wantSubstr {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q does not contain %q", err.Error(), s)
		}
	}
}

func TestService_ListProviders_AC03(t *testing.T) {
	svc, _ := newService()
	ctx := context.Background()

	t.Run("all providers sorted by id", func(t *testing.T) {
		got, err := svc.ListProviders(ctx, "")
		if err != nil {
			t.Fatalf("ListProviders: %v", err)
		}
		want := make([]string, 0, len(fixtureIDs))
		for _, f := range fixtureIDs {
			want = append(want, f.id)
		}
		sort.Strings(want)
		if !reflect.DeepEqual(ids(got), want) {
			t.Errorf("ids = %v, want %v", ids(got), want)
		}
	})

	t.Run("category paas only", func(t *testing.T) {
		got, err := svc.ListProviders(ctx, "paas")
		if err != nil {
			t.Fatalf("ListProviders: %v", err)
		}
		want := []string{"flyio", "railway", "render", "vercel"}
		if !reflect.DeepEqual(ids(got), want) {
			t.Errorf("ids = %v, want %v", ids(got), want)
		}
	})
}

func TestService_GetProvider_AC04(t *testing.T) {
	svc, repo := newService()
	got, err := svc.GetProvider(context.Background(), "railway")
	if err != nil {
		t.Fatalf("GetProvider: %v", err)
	}
	want, _ := repo.Get(context.Background(), "railway")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetProvider = %+v, want %+v", got, want)
	}
}

func TestService_CompareProviders_AC05(t *testing.T) {
	svc, _ := newService()
	got, err := svc.CompareProviders(context.Background(), []string{"gcp", "aws"})
	if err != nil {
		t.Fatalf("CompareProviders: %v", err)
	}
	if len(got) != 2 || got[0].Provider.ID != "gcp" || got[1].Provider.ID != "aws" {
		t.Fatalf("order = %v, want [gcp aws]", comparisonIDs(got))
	}
	wantGCP := saasinfo.SentimentCount{Positive: 1, Negative: 1, Mixed: 1}
	wantAWS := saasinfo.SentimentCount{Positive: 1, Negative: 1, Mixed: 1}
	if got[0].Sentiment != wantGCP {
		t.Errorf("gcp sentiment = %+v, want %+v", got[0].Sentiment, wantGCP)
	}
	if got[1].Sentiment != wantAWS {
		t.Errorf("aws sentiment = %+v, want %+v", got[1].Sentiment, wantAWS)
	}
}

func comparisonIDs(cs []saasinfo.Comparison) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Provider.ID)
	}
	return out
}

func reviewKeys(rs []saasinfo.Review) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.ProviderID+"|"+r.Title)
	}
	return out
}

func TestService_SearchReviews_AC06(t *testing.T) {
	svc, _ := newService()
	got, err := svc.SearchReviews(context.Background(), saasinfo.SearchParams{Query: "pricing"})
	if err != nil {
		t.Fatalf("SearchReviews: %v", err)
	}
	want := []string{
		"gcp|GCP pricing calculator",
		"vercel|Pricing changes",
		"aws|AWS pricing is complex",
		"aws|Second pricing thread",
		"railway|Railway deploys",
	}
	if !reflect.DeepEqual(reviewKeys(got.Reviews), want) {
		t.Errorf("reviews = %v, want %v", reviewKeys(got.Reviews), want)
	}
	if got.Total != 5 || got.Truncated {
		t.Errorf("total=%d truncated=%v, want 5 false", got.Total, got.Truncated)
	}
}

func manyReviewsService(n int) *saasinfo.Service {
	p := saasinfo.Provider{ID: "aws", Name: "AWS", Category: saasinfo.CategoryIaaS}
	for i := 0; i < n; i++ {
		p.Reviews = append(p.Reviews, review("aws", fmt.Sprintf("bulk %02d", i), fmt.Sprintf("2025-01-%02d", i%28+1), saasinfo.SentimentMixed, saasinfo.SourceBlog, "bulk"))
	}
	return saasinfo.NewService(&fakeRepo{providers: []saasinfo.Provider{p}})
}

func TestService_SearchReviews_AC06_LimitBoundary(t *testing.T) {
	cases := []struct {
		name          string
		matches       int
		limit         int
		wantLen       int
		wantTruncated bool
	}{
		{"limit 20 total 20", 20, 20, 20, false},
		{"limit 20 total 21", 21, 20, 20, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := manyReviewsService(tc.matches).SearchReviews(context.Background(), saasinfo.SearchParams{Query: "bulk", Limit: tc.limit})
			if err != nil {
				t.Fatalf("SearchReviews: %v", err)
			}
			if len(got.Reviews) != tc.wantLen || got.Total != tc.matches || got.Truncated != tc.wantTruncated {
				t.Errorf("len=%d total=%d truncated=%v, want %d %d %v", len(got.Reviews), got.Total, got.Truncated, tc.wantLen, tc.matches, tc.wantTruncated)
			}
		})
	}
}

func TestService_GetProvider_EC01_NotFound(t *testing.T) {
	svc, _ := newService()
	_, err := svc.GetProvider(context.Background(), "nope")
	requireNotFound(t, err, `provider not found: "nope"`, "aws", "railway", "supabase")
}

func TestService_CompareProviders_EC02_CountAfterDedupe(t *testing.T) {
	svc, _ := newService()
	cases := map[string][]string{
		"dedupe below 2": {"aws", "AWS"},
		"more than 5":    {"aws", "gcp", "azure", "railway", "vercel", "render"},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := svc.CompareProviders(context.Background(), in)
			requireInvalid(t, err)
		})
	}
}

func TestService_CompareProviders_EC03_ListsAllMissing(t *testing.T) {
	svc, _ := newService()
	_, err := svc.CompareProviders(context.Background(), []string{"aws", "nope", "x"})
	requireNotFound(t, err, `"nope"`, `"x"`)
}

func TestService_ListProviders_EC04_InvalidCategory(t *testing.T) {
	svc, _ := newService()
	_, err := svc.ListProviders(context.Background(), "foo")
	requireInvalid(t, err, "paas", "iaas", "edge", "baas")
}

func TestService_SearchReviews_EC05_QueryAndLimit(t *testing.T) {
	ctx := context.Background()

	t.Run("query validation", func(t *testing.T) {
		svc, _ := newService()
		cases := map[string]string{
			"empty":      "",
			"whitespace": "   ",
			"201 runes":  strings.Repeat("가", 201),
		}
		for name, q := range cases {
			t.Run(name, func(t *testing.T) {
				_, err := svc.SearchReviews(ctx, saasinfo.SearchParams{Query: q})
				requireInvalid(t, err)
			})
		}
		t.Run("200 runes ok", func(t *testing.T) {
			_, err := svc.SearchReviews(ctx, saasinfo.SearchParams{Query: strings.Repeat("가", 200)})
			if err != nil {
				t.Fatalf("SearchReviews: %v", err)
			}
		})
	})

	t.Run("limit clamp", func(t *testing.T) {
		svc := manyReviewsService(25)
		cases := []struct {
			limit   int
			wantLen int
		}{
			{0, 10},
			{-1, 10},
			{25, 20},
		}
		for _, tc := range cases {
			t.Run(fmt.Sprintf("limit %d", tc.limit), func(t *testing.T) {
				got, err := svc.SearchReviews(ctx, saasinfo.SearchParams{Query: "bulk", Limit: tc.limit})
				if err != nil {
					t.Fatalf("SearchReviews: %v", err)
				}
				if len(got.Reviews) != tc.wantLen || got.Total != 25 || !got.Truncated {
					t.Errorf("len=%d total=%d truncated=%v, want %d 25 true", len(got.Reviews), got.Total, got.Truncated, tc.wantLen)
				}
			})
		}
	})
}

func TestService_SearchReviews_EC06_NoResults(t *testing.T) {
	svc, _ := newService()
	got, err := svc.SearchReviews(context.Background(), saasinfo.SearchParams{Query: "zzz-no-match"})
	if err != nil {
		t.Fatalf("SearchReviews: %v", err)
	}
	if got.Reviews == nil || len(got.Reviews) != 0 || got.Total != 0 || got.Truncated {
		t.Errorf("result = %#v, want empty non-nil reviews, total 0", got)
	}
}

func TestService_EC08_NormalizesInput(t *testing.T) {
	svc, repo := newService()
	ctx := context.Background()

	t.Run("id", func(t *testing.T) {
		got, err := svc.GetProvider(ctx, " AWS ")
		if err != nil || got.ID != "aws" {
			t.Fatalf("GetProvider = %q, %v; want aws", got.ID, err)
		}
	})
	t.Run("category", func(t *testing.T) {
		got, err := svc.ListProviders(ctx, " PaaS ")
		if err != nil {
			t.Fatalf("ListProviders: %v", err)
		}
		if !reflect.DeepEqual(ids(got), []string{"flyio", "railway", "render", "vercel"}) {
			t.Errorf("ids = %v", ids(got))
		}
	})
	t.Run("compare ids", func(t *testing.T) {
		got, err := svc.CompareProviders(ctx, []string{" GCP", "aws "})
		if err != nil {
			t.Fatalf("CompareProviders: %v", err)
		}
		if !reflect.DeepEqual(comparisonIDs(got), []string{"gcp", "aws"}) {
			t.Errorf("ids = %v", comparisonIDs(got))
		}
	})
	t.Run("source_type and provider_ids", func(t *testing.T) {
		got, err := svc.SearchReviews(ctx, saasinfo.SearchParams{Query: "pricing", SourceType: " Blog ", ProviderIDs: []string{" AWS "}})
		if err != nil {
			t.Fatalf("SearchReviews: %v", err)
		}
		if !reflect.DeepEqual(reviewKeys(got.Reviews), []string{"aws|Second pricing thread"}) {
			t.Errorf("reviews = %v", reviewKeys(got.Reviews))
		}
		if repo.lastQuery.SourceType != saasinfo.SourceBlog {
			t.Errorf("repo source_type = %q, want blog", repo.lastQuery.SourceType)
		}
	})
}

func TestService_EC10_EmptyID(t *testing.T) {
	svc, _ := newService()
	ctx := context.Background()

	t.Run("get_provider", func(t *testing.T) {
		_, err := svc.GetProvider(ctx, "")
		requireInvalid(t, err, "id is required")
	})
	t.Run("compare_providers", func(t *testing.T) {
		_, err := svc.CompareProviders(ctx, []string{"aws", ""})
		requireInvalid(t, err, "id is required")
	})
	t.Run("search provider_ids", func(t *testing.T) {
		_, err := svc.SearchReviews(ctx, saasinfo.SearchParams{Query: "pricing", ProviderIDs: []string{""}})
		requireInvalid(t, err, "id is required")
	})
}

func TestService_SearchReviews_EC11_InvalidSourceType(t *testing.T) {
	svc, _ := newService()
	_, err := svc.SearchReviews(context.Background(), saasinfo.SearchParams{Query: "pricing", SourceType: "foo"})
	requireInvalid(t, err, "community_global", "community_kr", "review_site", "blog")
}

func TestService_SearchReviews_EC12_ProviderIDs(t *testing.T) {
	svc, _ := newService()
	ctx := context.Background()

	t.Run("unknown id", func(t *testing.T) {
		_, err := svc.SearchReviews(ctx, saasinfo.SearchParams{Query: "pricing", ProviderIDs: []string{"nope"}})
		if err == nil {
			t.Fatal("error = nil, want tool error for unknown provider id")
		}
		if !strings.Contains(err.Error(), `"nope"`) {
			t.Errorf("error %q does not name the unknown id", err.Error())
		}
	})
	t.Run("empty slice means no filter", func(t *testing.T) {
		got, err := svc.SearchReviews(ctx, saasinfo.SearchParams{Query: "pricing", ProviderIDs: []string{}})
		if err != nil {
			t.Fatalf("SearchReviews: %v", err)
		}
		if got.Total != 5 {
			t.Errorf("total = %d, want 5", got.Total)
		}
	})
}

func TestService_EC13_InputUpperBounds(t *testing.T) {
	svc, _ := newService()
	ctx := context.Background()

	t.Run("compare ids over 20", func(t *testing.T) {
		in := make([]string, 21)
		for i := range in {
			in[i] = "aws"
		}
		_, err := svc.CompareProviders(ctx, in)
		requireInvalid(t, err)
	})
	t.Run("provider_ids over 11", func(t *testing.T) {
		in := make([]string, 0, 12)
		for _, f := range fixtureIDs {
			in = append(in, f.id)
		}
		in = append(in, "aws")
		_, err := svc.SearchReviews(ctx, saasinfo.SearchParams{Query: "pricing", ProviderIDs: in})
		requireInvalid(t, err)
	})
}
