package seed

import (
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
)

var expectedProviders = []string{
	"aws", "azure", "cloudflare", "flyio", "gcp", "ncloud",
	"nhncloud", "railway", "render", "supabase", "vercel",
}

var allowedHosts = map[saasinfo.SourceType][]string{
	saasinfo.SourceCommunityGlobal: {"reddit.com", "news.ycombinator.com"},
	saasinfo.SourceReviewSite:      {"g2.com", "capterra.com", "trustradius.com"},
	saasinfo.SourceCommunityKR: {
		"news.hada.io", "okky.kr", "velog.io", "tistory.com", "brunch.co.kr",
		"blog.naver.com", "careerly.co.kr", "disquiet.io", "medium.com",
	},
}

var (
	htmlTag      = regexp.MustCompile(`<[a-zA-Z/][^>]*>`)
	markdownLink = regexp.MustCompile(`\[[^\]]*\]\([^)]*\)`)
)

func hostAllowed(host string, allowed []string) bool {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	for _, a := range allowed {
		if host == a || strings.HasSuffix(host, "."+a) {
			return true
		}
	}
	return false
}

func hasHangul(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

func TestSeedQuality_AC08(t *testing.T) {
	providers, err := Load(FS, time.Now().UTC())
	if err != nil {
		t.Fatalf("Load(FS) error = %v", err)
	}
	got := make([]string, 0, len(providers))
	for _, p := range providers {
		got = append(got, p.ID)
	}
	if strings.Join(got, ",") != strings.Join(expectedProviders, ",") {
		t.Fatalf("providers = %v, want %v", got, expectedProviders)
	}

	minPublished := "2024-12-01"
	for _, p := range providers {
		t.Run(p.ID, func(t *testing.T) {
			if n := len(p.Reviews); n < 8 || n > 10 {
				t.Errorf("reviews = %d, want 8~10", n)
			}
			if len(p.Pros) == 0 || len(p.Cons) == 0 {
				t.Errorf("pros = %d, cons = %d, want >= 1 each", len(p.Pros), len(p.Cons))
			}
			nonBlog, blog, positive := 0, 0, 0
			hostCount := map[string]int{}
			hasGCS := false
			for i, r := range p.Reviews {
				if r.PublishedAt < minPublished {
					t.Errorf("review %d published_at = %s, want >= %s", i, r.PublishedAt, minPublished)
				}
				u, err := url.Parse(r.URL)
				if err != nil {
					t.Errorf("review %d url parse: %v", i, err)
					continue
				}
				if u.Path == "" || u.Path == "/" || strings.HasPrefix(u.Path, "/search") || strings.Contains(u.Host, "example.") {
					t.Errorf("review %d url %q is a placeholder", i, r.URL)
				}
				hostCount[strings.TrimPrefix(u.Host, "www.")]++
				if r.SourceType == saasinfo.SourceBlog {
					blog++
				} else {
					nonBlog++
					if !hostAllowed(u.Host, allowedHosts[r.SourceType]) {
						t.Errorf("review %d host %q not allowed for %s", i, u.Host, r.SourceType)
					}
				}
				if r.Sentiment == saasinfo.SentimentPositive {
					positive++
				}
				if !hasHangul(r.Excerpt) {
					t.Errorf("review %d excerpt has no Hangul", i)
				}
				if htmlTag.MatchString(r.Excerpt) || markdownLink.MatchString(r.Excerpt) {
					t.Errorf("review %d excerpt has HTML or markdown link", i)
				}
				for _, topic := range r.Topics {
					if topic == "gcs" {
						hasGCS = true
					}
				}
			}
			if shortfall := max(0, 8-nonBlog); blog > shortfall {
				t.Errorf("blog = %d, want <= shortfall %d (community+review_site = %d)", blog, shortfall, nonBlog)
			}
			if positive == len(p.Reviews) {
				t.Errorf("all %d reviews are positive", positive)
			}
			for host, n := range hostCount {
				if n*10 > len(p.Reviews)*7 {
					t.Errorf("host %s has %d of %d reviews (> 70%%)", host, n, len(p.Reviews))
				}
			}
			if p.ID == "gcp" && !hasGCS {
				t.Errorf("gcp reviews have no gcs topic")
			}
		})
	}
}
