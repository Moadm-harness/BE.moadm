package saasinfo

import "context"

const (
	DefaultSearchLimit = 10
	MaxSearchLimit     = 20
)

type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return nil
}

func (s *Service) ListProviders(ctx context.Context, category string) ([]Provider, error) {
	return nil, nil
}

func (s *Service) GetProvider(ctx context.Context, id string) (Provider, error) {
	return Provider{}, nil
}

func (s *Service) CompareProviders(ctx context.Context, ids []string) ([]Comparison, error) {
	return nil, nil
}

func (s *Service) SearchReviews(ctx context.Context, params SearchParams) (SearchResult, error) {
	return SearchResult{}, nil
}
