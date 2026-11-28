package mcptool

import (
	"context"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
)

type tools struct {
	svc *saasinfo.Service
}

type listProvidersInput struct {
	Category string `json:"category,omitempty" jsonschema:"paas, iaas, edge, baas 중 하나. 비우면 전체"`
}

type getProviderInput struct {
	ID string `json:"id" jsonschema:"provider id (예: railway, gcp, aws)"`
}

type compareProvidersInput struct {
	IDs []string `json:"ids" jsonschema:"비교할 provider id 2~5개 (중복은 한 번만 셈)"`
}

type searchReviewsInput struct {
	Query       string   `json:"query" jsonschema:"검색어 1~200자"`
	ProviderIDs []string `json:"provider_ids,omitempty" jsonschema:"검색할 provider id 목록. 비우면 전체"`
	SourceType  string   `json:"source_type,omitempty" jsonschema:"community_global, community_kr, review_site, blog 중 하나"`
	Limit       int      `json:"limit,omitempty" jsonschema:"반환 개수. 0 이하면 10, 최대 20"`
}

type providerSummary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Summary  string `json:"summary"`
}

type listProvidersOutput struct {
	Providers []providerSummary `json:"providers"`
}

type reviewDTO struct {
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

type providerDetail struct {
	ID               string      `json:"id"`
	Name             string      `json:"name"`
	Category         string      `json:"category"`
	Summary          string      `json:"summary"`
	Website          string      `json:"website"`
	PricingSummary   string      `json:"pricing_summary"`
	FreeTier         string      `json:"free_tier"`
	PricingAsOf      string      `json:"pricing_as_of"`
	PricingSourceURL string      `json:"pricing_source_url"`
	KoreaRegion      string      `json:"korea_region"`
	Pros             []string    `json:"pros"`
	Cons             []string    `json:"cons"`
	Features         []string    `json:"features"`
	Reviews          []reviewDTO `json:"reviews"`
	Notice           string      `json:"notice"`
}

type sentimentDTO struct {
	Positive int `json:"positive"`
	Negative int `json:"negative"`
	Mixed    int `json:"mixed"`
}

type comparedProvider struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Category       string       `json:"category"`
	PricingSummary string       `json:"pricing_summary"`
	FreeTier       string       `json:"free_tier"`
	KoreaRegion    string       `json:"korea_region"`
	Pros           []string     `json:"pros"`
	Cons           []string     `json:"cons"`
	Features       []string     `json:"features"`
	Sentiment      sentimentDTO `json:"sentiment"`
}

type compareProvidersOutput struct {
	Providers []comparedProvider `json:"providers"`
}

type searchReviewDTO struct {
	ProviderID  string   `json:"provider_id"`
	SourceType  string   `json:"source_type"`
	SourceName  string   `json:"source_name"`
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Excerpt     string   `json:"excerpt"`
	Sentiment   string   `json:"sentiment"`
	Topics      []string `json:"topics"`
	PublishedAt string   `json:"published_at"`
}

type searchReviewsOutput struct {
	Reviews   []searchReviewDTO `json:"reviews"`
	Total     int               `json:"total"`
	Truncated bool              `json:"truncated"`
}

func (t *tools) listProviders(ctx context.Context, in listProvidersInput) (listProvidersOutput, error) {
	ps, err := t.svc.ListProviders(ctx, in.Category)
	if err != nil {
		return listProvidersOutput{}, err
	}
	out := listProvidersOutput{Providers: make([]providerSummary, 0, len(ps))}
	for _, p := range ps {
		out.Providers = append(out.Providers, providerSummary{ID: p.ID, Name: p.Name, Category: string(p.Category), Summary: p.Summary})
	}
	return out, nil
}

func (t *tools) getProvider(ctx context.Context, in getProviderInput) (providerDetail, error) {
	p, err := t.svc.GetProvider(ctx, in.ID)
	if err != nil {
		return providerDetail{}, err
	}
	out := providerDetail{
		ID: p.ID, Name: p.Name, Category: string(p.Category), Summary: p.Summary, Website: p.Website,
		PricingSummary: p.PricingSummary, FreeTier: p.FreeTier, PricingAsOf: p.PricingAsOf,
		PricingSourceURL: p.PricingSourceURL, KoreaRegion: p.KoreaRegion,
		Pros: orEmpty(p.Pros), Cons: orEmpty(p.Cons), Features: orEmpty(p.Features),
		Reviews: make([]reviewDTO, 0, len(p.Reviews)), Notice: notice,
	}
	for _, r := range p.Reviews {
		out.Reviews = append(out.Reviews, reviewDTO{
			SourceType: string(r.SourceType), SourceName: r.SourceName, URL: r.URL, Title: r.Title, Excerpt: r.Excerpt,
			Sentiment: string(r.Sentiment), Topics: orEmpty(r.Topics), PublishedAt: r.PublishedAt, VerifiedAt: r.VerifiedAt,
		})
	}
	return out, nil
}

func (t *tools) compareProviders(ctx context.Context, in compareProvidersInput) (compareProvidersOutput, error) {
	cs, err := t.svc.CompareProviders(ctx, in.IDs)
	if err != nil {
		return compareProvidersOutput{}, err
	}
	out := compareProvidersOutput{Providers: make([]comparedProvider, 0, len(cs))}
	for _, c := range cs {
		p := c.Provider
		out.Providers = append(out.Providers, comparedProvider{
			ID: p.ID, Name: p.Name, Category: string(p.Category), PricingSummary: p.PricingSummary,
			FreeTier: p.FreeTier, KoreaRegion: p.KoreaRegion,
			Pros: orEmpty(p.Pros), Cons: orEmpty(p.Cons), Features: orEmpty(p.Features),
			Sentiment: sentimentDTO{Positive: c.Sentiment.Positive, Negative: c.Sentiment.Negative, Mixed: c.Sentiment.Mixed},
		})
	}
	return out, nil
}

func (t *tools) searchReviews(ctx context.Context, in searchReviewsInput) (searchReviewsOutput, error) {
	res, err := t.svc.SearchReviews(ctx, saasinfo.SearchParams{
		Query: in.Query, ProviderIDs: in.ProviderIDs, SourceType: in.SourceType, Limit: in.Limit,
	})
	if err != nil {
		return searchReviewsOutput{}, err
	}
	out := searchReviewsOutput{Reviews: make([]searchReviewDTO, 0, len(res.Reviews)), Total: res.Total, Truncated: res.Truncated}
	for _, r := range res.Reviews {
		out.Reviews = append(out.Reviews, searchReviewDTO{
			ProviderID: r.ProviderID, SourceType: string(r.SourceType), SourceName: r.SourceName, URL: r.URL,
			Title: r.Title, Excerpt: r.Excerpt, Sentiment: string(r.Sentiment), Topics: orEmpty(r.Topics),
			PublishedAt: r.PublishedAt,
		})
	}
	return out, nil
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
