package gitfetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
)

const (
	githubBaseURL  = "https://github.com"
	defaultRef     = "HEAD"
	defaultTimeout = 60 * time.Second
	maxRedirects   = 5
)

var (
	zipMagic       = []byte("PK\x03\x04")
	redirectHosts  = map[string]bool{"github.com": true, "codeload.github.com": true}
	errBadRedirect = errors.New("redirect leaves the allowed GitHub hosts")
)

// Fetcher downloads the zip archive of a public GitHub repository.
type Fetcher struct {
	client  *http.Client
	baseURL string
	timeout time.Duration
}

// New returns a Fetcher for https://github.com that follows redirects only to GitHub hosts.
func New() *Fetcher {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		panic("gitfetch: http.DefaultTransport is not an *http.Transport")
	}
	return &Fetcher{
		client:  &http.Client{Transport: transport.Clone(), CheckRedirect: checkRedirect},
		baseURL: githubBaseURL,
		timeout: defaultTimeout,
	}
}

// Fetch starts the archive download and returns its body. The caller must close it.
// A missing or private repository gives preset.ErrRepositoryNotFound; other failures wrap preset.ErrUpstreamFailed.
func (f *Fetcher) Fetch(ctx context.Context, src preset.RepoSource) (io.ReadCloser, error) {
	if err := src.Validate(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.archiveURL(src), nil)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("%w: build request: %w", preset.ErrUpstreamFailed, err)
	}
	resp, err := f.client.Do(req) //nolint:bodyclose // archiveBody owns resp.Body and the caller closes it.
	if err != nil {
		cancel()
		return nil, fmt.Errorf("%w: %w", preset.ErrUpstreamFailed, err)
	}
	body := &archiveBody{body: resp.Body, cancel: cancel}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		_ = body.Close()
		return nil, fmt.Errorf("%w: %s/%s", preset.ErrRepositoryNotFound, src.Owner, src.Repo)
	case resp.StatusCode != http.StatusOK:
		_ = body.Close()
		return nil, fmt.Errorf("%w: status %d", preset.ErrUpstreamFailed, resp.StatusCode)
	}
	head := make([]byte, len(zipMagic))
	if _, err := io.ReadFull(body, head); err != nil || !bytes.Equal(head, zipMagic) {
		_ = body.Close()
		return nil, fmt.Errorf("%w: response is not a zip archive", preset.ErrUpstreamFailed)
	}
	body.head = head
	return body, nil
}

func (f *Fetcher) archiveURL(src preset.RepoSource) string {
	ref := defaultRef
	if src.Ref != "" {
		parts := strings.Split(src.Ref, "/")
		for i, p := range parts {
			parts[i] = url.PathEscape(p)
		}
		ref = strings.Join(parts, "/")
	}
	return f.baseURL + "/" + url.PathEscape(src.Owner) + "/" + url.PathEscape(src.Repo) + "/archive/" + ref + ".zip"
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	if req.URL.Scheme != "https" || !redirectHosts[req.URL.Host] {
		return errBadRedirect
	}
	return nil
}

// Why: Fetch reads the zip signature to check it, so Read gives those bytes back first. Close also ends the download timeout.
type archiveBody struct {
	head   []byte
	body   io.ReadCloser
	cancel context.CancelFunc
}

func (b *archiveBody) Read(p []byte) (int, error) {
	if len(b.head) > 0 {
		n := copy(p, b.head)
		b.head = b.head[n:]
		return n, nil
	}
	n, err := b.body.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, fmt.Errorf("%w: read archive: %w", preset.ErrUpstreamFailed, err)
	}
	return n, err
}

func (b *archiveBody) Close() error {
	defer b.cancel()
	return b.body.Close()
}
