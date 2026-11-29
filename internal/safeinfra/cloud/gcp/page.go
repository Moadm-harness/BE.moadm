package gcp

import (
	"context"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const maxPagesPerCall = 5

type fetchFunc[T any] func(ctx context.Context, token string) (items []T, next string, err error)

// Why: a page token cannot point inside a page, so a cursor keeps the start token of the current page plus a
// skip counted after the region filter; pages have a fixed size, so a token is always read with the same parameters.
func page[T any](ctx context.Context, req cloud.PageReq, fetch fetchFunc[T]) ([]T, *cloud.PageNext, error) {
	if req.Limit < 1 || req.Skip < 0 {
		return nil, nil, &cloud.Error{Code: cloud.CodeInvalidArgument, Message: "limit must be positive and skip must not be negative"}
	}
	token, skip := req.Token, req.Skip
	out := make([]T, 0, req.Limit)
	for range maxPagesPerCall {
		need := req.Limit - len(out)
		items, next, err := fetch(ctx, token)
		if err != nil {
			return nil, nil, toCloudError(err)
		}
		if skip >= len(items) {
			skip -= len(items)
		} else {
			take := min(len(items)-skip, need)
			out = append(out, items[skip:skip+take]...)
			if used := skip + take; used < len(items) {
				return out, &cloud.PageNext{Token: token, Skip: used}, nil
			}
			skip = 0
		}
		if next == "" {
			return out, nil, nil
		}
		token = next
		if len(out) == req.Limit {
			return out, &cloud.PageNext{Token: token}, nil
		}
	}
	return out, &cloud.PageNext{Token: token, Skip: skip}, nil
}
