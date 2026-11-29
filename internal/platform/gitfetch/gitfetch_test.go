package gitfetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
)

const zipBody = "PK\x03\x04rest of the archive"

type fakeGitHub struct {
	mu    sync.Mutex
	paths []string
}

func (g *fakeGitHub) record(r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.paths = append(g.paths, r.URL.EscapedPath())
}

func (g *fakeGitHub) requested() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string{}, g.paths...)
}

func newTestFetcher(t *testing.T, handler http.HandlerFunc) (*Fetcher, *fakeGitHub) {
	t.Helper()
	g := &fakeGitHub{}
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.record(r)
		handler(w, r)
	}))
	t.Cleanup(ts.Close)
	return &Fetcher{client: ts.Client(), baseURL: ts.URL, timeout: 2 * time.Second}, g
}

func readAll(t *testing.T, rc io.ReadCloser) string {
	t.Helper()
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(data)
}

func TestFetch_ReturnsArchive(t *testing.T) {
	f, g := newTestFetcher(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, zipBody)
	})
	rc, err := f.Fetch(context.Background(), preset.RepoSource{Owner: "octo", Repo: "harness"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if got := readAll(t, rc); got != zipBody {
		t.Errorf("body = %q, want the whole archive including the signature", got)
	}
	if got := g.requested(); len(got) != 1 || got[0] != "/octo/harness/archive/HEAD.zip" {
		t.Errorf("requested = %v, want /octo/harness/archive/HEAD.zip", got)
	}
}

func TestFetch_RefPath(t *testing.T) {
	f, g := newTestFetcher(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, zipBody)
	})
	rc, err := f.Fetch(context.Background(), preset.RepoSource{Owner: "octo", Repo: "harness", Ref: "feature/v1.2"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	_ = readAll(t, rc)
	if got := g.requested(); len(got) != 1 || got[0] != "/octo/harness/archive/feature/v1.2.zip" {
		t.Errorf("requested = %v, want /octo/harness/archive/feature/v1.2.zip", got)
	}
}

func TestFetch_InvalidSourceMakesNoRequest(t *testing.T) {
	f, g := newTestFetcher(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, zipBody)
	})
	bad := []preset.RepoSource{
		{Owner: "..", Repo: "harness"},
		{Owner: "octo", Repo: "a/b"},
		{Owner: "octo", Repo: "harness", Ref: "../../etc"},
		{Owner: "octo@evil.example", Repo: "x"},
	}
	for _, src := range bad {
		if _, err := f.Fetch(context.Background(), src); !errors.Is(err, preset.ErrInvalidRepository) {
			t.Errorf("Fetch(%+v) error = %v, want ErrInvalidRepository", src, err)
		}
	}
	if got := g.requested(); len(got) != 0 {
		t.Errorf("requested = %v for invalid sources, want none", got)
	}
}

func TestFetch_NotFound(t *testing.T) {
	f, _ := newTestFetcher(t, func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})
	_, err := f.Fetch(context.Background(), preset.RepoSource{Owner: "octo", Repo: "private"})
	if !errors.Is(err, preset.ErrRepositoryNotFound) || errors.Is(err, preset.ErrUpstreamFailed) {
		t.Errorf("Fetch error = %v, want ErrRepositoryNotFound only", err)
	}
}

func TestFetch_UpstreamFailures(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"status_500": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"status_403": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
		"html_body":  func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>rate limited</html>") },
		"short_body": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "PK") },
		"empty_body": func(w http.ResponseWriter, _ *http.Request) {},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			f, _ := newTestFetcher(t, h)
			_, err := f.Fetch(context.Background(), preset.RepoSource{Owner: "octo", Repo: "harness"})
			if !errors.Is(err, preset.ErrUpstreamFailed) {
				t.Errorf("Fetch error = %v, want ErrUpstreamFailed", err)
			}
		})
	}
}

func TestFetch_Timeout(t *testing.T) {
	release := make(chan struct{})
	f, _ := newTestFetcher(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)
	f.timeout = 50 * time.Millisecond
	_, err := f.Fetch(context.Background(), preset.RepoSource{Owner: "octo", Repo: "slow"})
	if !errors.Is(err, preset.ErrUpstreamFailed) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Fetch error = %v, want ErrUpstreamFailed wrapping DeadlineExceeded", err)
	}
}

func TestFetch_TimeoutWhileReadingBody(t *testing.T) {
	release := make(chan struct{})
	f, _ := newTestFetcher(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, zipBody)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)
	f.timeout = 100 * time.Millisecond
	rc, err := f.Fetch(context.Background(), preset.RepoSource{Owner: "octo", Repo: "slow"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	defer func() { _ = rc.Close() }()
	if _, err := io.ReadAll(rc); !errors.Is(err, preset.ErrUpstreamFailed) {
		t.Errorf("read error = %v, want ErrUpstreamFailed", err)
	}
}

func TestFetch_ContextCanceledByCaller(t *testing.T) {
	f, _ := newTestFetcher(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, zipBody)
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.Fetch(ctx, preset.RepoSource{Owner: "octo", Repo: "harness"}); !errors.Is(err, preset.ErrUpstreamFailed) {
		t.Errorf("Fetch error = %v, want ErrUpstreamFailed", err)
	}
}

func TestCheckRedirect(t *testing.T) {
	req := func(raw string) *http.Request {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Request{URL: u}
	}
	via := func(n int) []*http.Request { return make([]*http.Request, n) }

	allowed := []string{
		"https://codeload.github.com/octo/harness/zip/refs/heads/main",
		"https://github.com/octo/harness/archive/refs/heads/main.zip",
	}
	for _, u := range allowed {
		if err := checkRedirect(req(u), via(1)); err != nil {
			t.Errorf("checkRedirect(%s) = %v, want nil", u, err)
		}
	}
	rejected := []string{
		"http://codeload.github.com/octo/harness/zip/main",
		"https://evil.example/octo/harness.zip",
		"https://codeload.github.com.evil.example/x.zip",
		"https://github.com:8443/octo/harness.zip",
		"https://127.0.0.1/x.zip",
		"https://169.254.169.254/latest/meta-data",
		"https://raw.githubusercontent.com/octo/harness/main/x",
	}
	for _, u := range rejected {
		if err := checkRedirect(req(u), via(1)); err == nil {
			t.Errorf("checkRedirect(%s) = nil, want an error", u)
		}
	}
	if err := checkRedirect(req(allowed[0]), via(maxRedirects)); err != nil {
		t.Errorf("redirect number %d = %v, want allowed", maxRedirects, err)
	}
	if err := checkRedirect(req(allowed[0]), via(maxRedirects+1)); err == nil {
		t.Errorf("redirect number %d allowed, want stop", maxRedirects+1)
	}
}

func TestFetch_RedirectToOtherHostIsUpstreamFailure(t *testing.T) {
	f, _ := newTestFetcher(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/x.zip", http.StatusFound)
	})
	f.client.CheckRedirect = checkRedirect
	_, err := f.Fetch(context.Background(), preset.RepoSource{Owner: "octo", Repo: "harness"})
	if !errors.Is(err, preset.ErrUpstreamFailed) || !strings.Contains(err.Error(), errBadRedirect.Error()) {
		t.Errorf("Fetch error = %v, want ErrUpstreamFailed from the redirect check", err)
	}
}

func TestNew_UsesGitHub(t *testing.T) {
	f := New()
	if f.baseURL != "https://github.com" || f.timeout != 60*time.Second || f.client.CheckRedirect == nil {
		t.Errorf("New() = base %q timeout %v redirect check %v", f.baseURL, f.timeout, f.client.CheckRedirect != nil)
	}
}
