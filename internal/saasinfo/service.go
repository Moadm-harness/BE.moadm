package saasinfo

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	DefaultSearchLimit = 10
	MaxSearchLimit     = 20

	MaxCompareInput  = 20
	MinCompare       = 2
	MaxCompare       = 5
	MaxProviderIDs   = 11
	MaxQueryRunes    = 200
	errIDRequiredMsg = "id is required"
)

var idPattern = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

// Service validates and normalizes tool input before reading from the Repository.
type Service struct {
	repo Repository
}

// NewService returns a Service backed by repo.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// Normalize trims, lowercases and NFC-normalizes an identifier-like input.
func Normalize(s string) string {
	return norm.NFC.String(strings.ToLower(strings.TrimSpace(s)))
}

// ListProviders returns providers sorted by id, optionally filtered by category.
func (s *Service) ListProviders(ctx context.Context, category string) ([]Provider, error) {
	c := Category(Normalize(category))
	if c != "" && !c.Valid() {
		return nil, invalidf("category %q must be one of: %s", echo(category), joinValues(Categories))
	}
	providers, err := s.repo.List(ctx, c)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(providers, func(i, j int) bool { return providers[i].ID < providers[j].ID })
	if providers == nil {
		providers = []Provider{}
	}
	return providers, nil
}

// GetProvider returns one provider with its reviews.
func (s *Service) GetProvider(ctx context.Context, id string) (Provider, error) {
	nid := Normalize(id)
	if nid == "" {
		return Provider{}, invalidf(errIDRequiredMsg)
	}
	if idPattern.MatchString(nid) {
		p, err := s.repo.Get(ctx, nid)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return Provider{}, err
		}
	}
	return Provider{}, s.notFound(ctx, []string{nid})
}

// CompareProviders returns 2 to 5 distinct providers in request order with sentiment counts.
func (s *Service) CompareProviders(ctx context.Context, ids []string) ([]Comparison, error) {
	if len(ids) > MaxCompareInput {
		return nil, invalidf("ids accepts at most %d items, got %d", MaxCompareInput, len(ids))
	}
	wanted, err := normalizeIDs(ids)
	if err != nil {
		return nil, err
	}
	if len(wanted) < MinCompare || len(wanted) > MaxCompare {
		return nil, invalidf("compare_providers needs %d to %d distinct ids, got %d", MinCompare, MaxCompare, len(wanted))
	}
	found, err := s.repo.GetMany(ctx, wanted)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Provider, len(found))
	for _, p := range found {
		byID[p.ID] = p
	}
	missing := missingIDs(wanted, func(id string) bool { _, ok := byID[id]; return ok })
	if len(missing) > 0 {
		return nil, s.notFound(ctx, missing)
	}
	out := make([]Comparison, 0, len(wanted))
	for _, id := range wanted {
		p := byID[id]
		out = append(out, Comparison{Provider: p, Sentiment: countSentiment(p.Reviews)})
	}
	return out, nil
}

// SearchReviews matches reviews by query and filters, newest first.
func (s *Service) SearchReviews(ctx context.Context, params SearchParams) (SearchResult, error) {
	query := norm.NFC.String(strings.TrimSpace(params.Query))
	if query == "" {
		return SearchResult{}, invalidf("query is required")
	}
	if n := utf8.RuneCountInString(query); n > MaxQueryRunes {
		return SearchResult{}, invalidf("query must be at most %d characters, got %d", MaxQueryRunes, n)
	}
	source := SourceType(Normalize(params.SourceType))
	if source != "" && !source.Valid() {
		return SearchResult{}, invalidf("source_type %q must be one of: %s", echo(params.SourceType), joinValues(SourceTypes))
	}
	if len(params.ProviderIDs) > MaxProviderIDs {
		return SearchResult{}, invalidf("provider_ids accepts at most %d items, got %d", MaxProviderIDs, len(params.ProviderIDs))
	}
	providerIDs, err := normalizeIDs(params.ProviderIDs)
	if err != nil {
		return SearchResult{}, err
	}
	if len(providerIDs) > 0 {
		if err := s.requireExisting(ctx, providerIDs); err != nil {
			return SearchResult{}, err
		}
	}

	reviews, err := s.repo.Search(ctx, ReviewFilter{Query: query, ProviderIDs: providerIDs, SourceType: source})
	if err != nil {
		return SearchResult{}, err
	}
	sort.SliceStable(reviews, func(i, j int) bool {
		if reviews[i].PublishedAt != reviews[j].PublishedAt {
			return reviews[i].PublishedAt > reviews[j].PublishedAt
		}
		return reviews[i].ProviderID < reviews[j].ProviderID
	})

	limit := clampLimit(params.Limit)
	result := SearchResult{Total: len(reviews), Truncated: len(reviews) > limit}
	if result.Truncated {
		reviews = reviews[:limit]
	}
	result.Reviews = reviews
	if result.Reviews == nil {
		result.Reviews = []Review{}
	}
	return result, nil
}

func clampLimit(limit int) int {
	switch {
	case limit <= 0:
		return DefaultSearchLimit
	case limit > MaxSearchLimit:
		return MaxSearchLimit
	default:
		return limit
	}
}

func normalizeIDs(ids []string) ([]string, error) {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id := Normalize(raw)
		if id == "" {
			return nil, invalidf(errIDRequiredMsg)
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func (s *Service) requireExisting(ctx context.Context, ids []string) error {
	valid, err := s.validIDs(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(valid))
	for _, id := range valid {
		known[id] = true
	}
	missing := missingIDs(ids, func(id string) bool { return known[id] })
	if len(missing) > 0 {
		return &NotFoundError{Missing: missing, Valid: valid}
	}
	return nil
}

func missingIDs(ids []string, exists func(string) bool) []string {
	var missing []string
	for _, id := range ids {
		if !exists(id) {
			missing = append(missing, id)
		}
	}
	return missing
}

func (s *Service) notFound(ctx context.Context, missing []string) error {
	valid, err := s.validIDs(ctx)
	if err != nil {
		return err
	}
	return &NotFoundError{Missing: missing, Valid: valid}
}

func (s *Service) validIDs(ctx context.Context) ([]string, error) {
	providers, err := s.repo.List(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("provider id 목록 조회 실패: %w", err)
	}
	out := make([]string, 0, len(providers))
	for _, p := range providers {
		out = append(out, p.ID)
	}
	sort.Strings(out)
	return out, nil
}

func countSentiment(reviews []Review) SentimentCount {
	var c SentimentCount
	for _, r := range reviews {
		switch r.Sentiment {
		case SentimentPositive:
			c.Positive++
		case SentimentNegative:
			c.Negative++
		case SentimentMixed:
			c.Mixed++
		}
	}
	return c
}
