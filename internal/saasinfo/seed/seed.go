package seed

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
)

const Dir = "data"

const (
	dateLayout      = "2006-01-02"
	maxTitleRunes   = 200
	maxSourceRunes  = 100
	maxExcerptRunes = 300
)

var (
	idPattern    = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	datePattern  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	topicPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	utf8BOM      = []byte("\xef\xbb\xbf")
)

type providerFile struct {
	ID               string       `json:"id"`
	Name             string       `json:"name"`
	Category         string       `json:"category"`
	Summary          string       `json:"summary"`
	Website          string       `json:"website"`
	PricingSummary   string       `json:"pricing_summary"`
	FreeTier         string       `json:"free_tier"`
	PricingAsOf      string       `json:"pricing_as_of"`
	PricingSourceURL string       `json:"pricing_source_url"`
	KoreaRegion      string       `json:"korea_region"`
	Pros             []string     `json:"pros"`
	Cons             []string     `json:"cons"`
	Features         []string     `json:"features"`
	Reviews          []reviewFile `json:"reviews"`
}

type reviewFile struct {
	SourceType  string   `json:"source_type"`
	SourceName  string   `json:"source_name"`
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Excerpt     string   `json:"excerpt"`
	Sentiment   string   `json:"sentiment"`
	Topics      []string `json:"topics"`
	PublishedAt string   `json:"published_at"`
	VerifiedAt  string   `json:"verified_at"`
}

// Load reads every Dir/*.json file of fsys, validates it against now (UTC) and returns providers sorted by file name.
func Load(fsys fs.FS, now time.Time) ([]saasinfo.Provider, error) {
	names, err := fs.Glob(fsys, Dir+"/*.json")
	if err != nil {
		return nil, fmt.Errorf("seed: list %s: %w", Dir, err)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("seed: no %s/*.json files", Dir)
	}
	sort.Strings(names)

	var errs []error
	providers := make([]saasinfo.Provider, 0, len(names))
	seen := map[string]string{}
	for _, name := range names {
		file := path.Base(name)
		p, err := loadFile(fsys, name, now)
		if err != nil {
			errs = append(errs, fmt.Errorf("seed %s: %w", file, err))
			continue
		}
		if prev, dup := seen[p.ID]; dup {
			errs = append(errs, fmt.Errorf("seed %s: duplicate id %q (also in %s)", file, p.ID, prev))
			continue
		}
		seen[p.ID] = file
		providers = append(providers, p)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return providers, nil
}

func loadFile(fsys fs.FS, name string, now time.Time) (saasinfo.Provider, error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return saasinfo.Provider{}, err
	}
	data = bytes.TrimPrefix(data, utf8BOM)
	if !utf8.Valid(data) {
		return saasinfo.Provider{}, errors.New("file is not valid UTF-8")
	}
	var pf providerFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&pf); err != nil {
		return saasinfo.Provider{}, fmt.Errorf("decode: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return saasinfo.Provider{}, errors.New("decode: trailing data after JSON object")
	}
	normalizeText(&pf)

	v := &validator{}
	p := v.provider(pf, path.Base(name), now)
	if len(v.issues) > 0 {
		return saasinfo.Provider{}, errors.New(strings.Join(v.issues, "; "))
	}
	return p, nil
}

func normalizeText(pf *providerFile) {
	for _, s := range []*string{&pf.ID, &pf.Name, &pf.Category, &pf.Summary, &pf.Website, &pf.PricingSummary,
		&pf.FreeTier, &pf.PricingAsOf, &pf.PricingSourceURL, &pf.KoreaRegion} {
		*s = norm.NFC.String(*s)
	}
	for _, list := range [][]string{pf.Pros, pf.Cons, pf.Features} {
		for i := range list {
			list[i] = norm.NFC.String(list[i])
		}
	}
	for i := range pf.Reviews {
		r := &pf.Reviews[i]
		for _, s := range []*string{&r.SourceType, &r.SourceName, &r.URL, &r.Title, &r.Excerpt, &r.Sentiment,
			&r.PublishedAt, &r.VerifiedAt} {
			*s = norm.NFC.String(*s)
		}
		for j := range r.Topics {
			r.Topics[j] = norm.NFC.String(r.Topics[j])
		}
	}
}

type validator struct {
	issues []string
}

func (v *validator) fail(field, format string, args ...any) {
	v.issues = append(v.issues, field+": "+fmt.Sprintf(format, args...))
}

func (v *validator) provider(pf providerFile, file string, now time.Time) saasinfo.Provider {
	if !idPattern.MatchString(pf.ID) {
		v.fail("id", "%q must match %s", pf.ID, idPattern)
	} else if file != pf.ID+".json" {
		v.fail("id", "%q does not match file name", pf.ID)
	}
	category := saasinfo.Category(pf.Category)
	if !category.Valid() {
		v.fail("category", "%q is not an allowed value", pf.Category)
	}
	v.required("name", pf.Name)
	v.required("summary", pf.Summary)
	for _, f := range [][2]string{
		{"name", pf.Name}, {"summary", pf.Summary}, {"pricing_summary", pf.PricingSummary},
		{"free_tier", pf.FreeTier}, {"korea_region", pf.KoreaRegion},
	} {
		v.text(f[0], f[1])
	}
	website := v.httpsURL("website", pf.Website)
	pricingSource := v.httpsURL("pricing_source_url", pf.PricingSourceURL)
	if _, ok := v.date("pricing_as_of", pf.PricingAsOf); !ok {
		pf.PricingAsOf = ""
	}
	v.points("pros", pf.Pros)
	v.points("cons", pf.Cons)
	v.points("features", pf.Features)

	p := saasinfo.Provider{
		ID: pf.ID, Name: pf.Name, Category: category, Summary: pf.Summary,
		Website: website, PricingSummary: pf.PricingSummary, FreeTier: pf.FreeTier,
		PricingAsOf: pf.PricingAsOf, PricingSourceURL: pricingSource, KoreaRegion: pf.KoreaRegion,
		Pros: pf.Pros, Cons: pf.Cons, Features: pf.Features,
		Reviews: make([]saasinfo.Review, 0, len(pf.Reviews)),
	}
	urls := map[string]int{}
	for i, rf := range pf.Reviews {
		r := v.review(fmt.Sprintf("reviews[%d]", i), rf, now)
		r.ProviderID = pf.ID
		if r.URL != "" {
			if prev, dup := urls[r.URL]; dup {
				v.fail(fmt.Sprintf("reviews[%d].url", i), "duplicates reviews[%d] after normalization", prev)
			}
			urls[r.URL] = i
		}
		p.Reviews = append(p.Reviews, r)
	}
	return p
}

func (v *validator) review(field string, rf reviewFile, now time.Time) saasinfo.Review {
	source := saasinfo.SourceType(rf.SourceType)
	if !source.Valid() {
		v.fail(field+".source_type", "%q is not an allowed value", rf.SourceType)
	}
	sentiment := saasinfo.Sentiment(rf.Sentiment)
	if !sentiment.Valid() {
		v.fail(field+".sentiment", "%q is not an allowed value", rf.Sentiment)
	}
	v.text(field+".source_name", rf.SourceName)
	v.maxRunes(field+".source_name", rf.SourceName, maxSourceRunes)
	v.required(field+".title", rf.Title)
	v.text(field+".title", rf.Title)
	v.maxRunes(field+".title", rf.Title, maxTitleRunes)
	v.required(field+".excerpt", rf.Excerpt)
	v.text(field+".excerpt", rf.Excerpt)
	v.maxRunes(field+".excerpt", rf.Excerpt, maxExcerptRunes)
	link := v.httpsURL(field+".url", rf.URL)

	published, okP := v.date(field+".published_at", rf.PublishedAt)
	verified, okV := v.date(field+".verified_at", rf.VerifiedAt)
	if okP && okV && published.After(verified) {
		v.fail(field+".published_at", "%s is after verified_at %s", rf.PublishedAt, rf.VerifiedAt)
	}
	today := now.UTC().Truncate(24 * time.Hour)
	if okV && verified.After(today.AddDate(0, 0, 1)) {
		v.fail(field+".verified_at", "%s is later than today (UTC) plus one day", rf.VerifiedAt)
	}
	v.topics(field+".topics", rf.Topics)

	return saasinfo.Review{
		SourceType: source, SourceName: rf.SourceName, URL: link, Title: rf.Title, Excerpt: rf.Excerpt,
		Sentiment: sentiment, Topics: rf.Topics, PublishedAt: rf.PublishedAt, VerifiedAt: rf.VerifiedAt,
	}
}

func (v *validator) required(field, s string) {
	if strings.TrimSpace(s) == "" {
		v.fail(field, "must not be empty")
	}
}

func (v *validator) maxRunes(field, s string, limit int) {
	if n := utf8.RuneCountInString(s); n > limit {
		v.fail(field, "has %d characters, limit %d", n, limit)
	}
}

func (v *validator) text(field, s string) {
	for _, r := range s {
		if forbiddenRune(r) {
			v.fail(field, "contains forbidden character %U", r)
			return
		}
	}
}

// Why: seed text reaches LLM clients, so invisible or direction-changing characters are rejected.
func forbiddenRune(r rune) bool {
	switch {
	case unicode.IsControl(r):
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F:
		return true
	case r >= 0x200B && r <= 0x200D, r == 0x2060, r == 0xFEFF:
		return true
	}
	return false
}

func (v *validator) httpsURL(field, raw string) string {
	v.text(field, raw)
	normalized, err := NormalizeURL(raw)
	if err != nil {
		v.fail(field, "%v", err)
		return ""
	}
	u, _ := url.Parse(normalized)
	if u.Scheme != "https" || u.Host == "" {
		v.fail(field, "%q must be an https URL with a host", raw)
		return ""
	}
	return normalized
}

func (v *validator) date(field, s string) (time.Time, bool) {
	if !datePattern.MatchString(s) {
		v.fail(field, "%q must be YYYY-MM-DD", s)
		return time.Time{}, false
	}
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		v.fail(field, "%q is not a valid date", s)
		return time.Time{}, false
	}
	return t, true
}

func (v *validator) points(field string, items []string) {
	seen := map[string]bool{}
	for i, s := range items {
		f := fmt.Sprintf("%s[%d]", field, i)
		v.required(f, s)
		v.text(f, s)
		if seen[s] {
			v.fail(f, "duplicate %q", s)
		}
		seen[s] = true
	}
}

func (v *validator) topics(field string, topics []string) {
	if len(topics) == 0 {
		v.fail(field, "must have at least one topic")
		return
	}
	seen := map[string]bool{}
	for i, t := range topics {
		f := fmt.Sprintf("%s[%d]", field, i)
		if !topicPattern.MatchString(t) {
			v.fail(f, "%q must be lowercase kebab-case", t)
		}
		if seen[t] {
			v.fail(f, "duplicate %q", t)
		}
		seen[t] = true
	}
}

// NormalizeURL lowercases scheme and host, drops the fragment and utm_* query parameters, and trims trailing slashes.
func NormalizeURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	u.RawFragment = ""
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	u.RawQuery = dropTracking(u.RawQuery)
	u.ForceQuery = false
	return u.String(), nil
}

func dropTracking(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	kept := make([]string, 0)
	for _, part := range strings.Split(rawQuery, "&") {
		key, _, _ := strings.Cut(part, "=")
		if part == "" || strings.HasPrefix(strings.ToLower(key), "utm_") {
			continue
		}
		kept = append(kept, part)
	}
	return strings.Join(kept, "&")
}
