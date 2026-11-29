package saasinfo

import "context"

type Repository interface {
	List(ctx context.Context, category Category) ([]Provider, error)
	Get(ctx context.Context, id string) (Provider, error)
	GetMany(ctx context.Context, ids []string) ([]Provider, error)
	Search(ctx context.Context, filter ReviewFilter) ([]Review, error)
}
