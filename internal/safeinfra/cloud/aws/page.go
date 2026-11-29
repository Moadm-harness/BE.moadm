package aws

import (
	"context"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const maxPagesPerCall = 5

type pageSize struct {
	min, max int
}

var (
	ec2PageSize = pageSize{min: 5, max: 1000}
	rdsPageSize = pageSize{min: 20, max: 100}
	s3PageSize  = pageSize{min: 1, max: 10000}
)

func (p pageSize) clamp(n int) int32 {
	return int32(min(max(n, p.min), p.max)) //nolint:gosec // Why: the value is clamped to p.max (at most 10000).
}

type fetchFunc[T any] func(ctx context.Context, token string, size int32) (items []T, next string, err error)

// Why: AWS page tokens cannot point inside a page, so a cursor keeps the start token of the current
// page plus a skip, and the page is read again with a size that covers skip+limit.
func page[T any](ctx context.Context, req cloud.PageReq, size pageSize, fetch fetchFunc[T]) ([]T, *cloud.PageNext, error) {
	if req.Limit < 1 || req.Skip < 0 {
		return nil, nil, &cloud.Error{Code: cloud.CodeInvalidArgument, Message: "limit must be positive and skip must not be negative"}
	}
	token, skip := req.Token, req.Skip
	out := make([]T, 0, req.Limit)
	for range maxPagesPerCall {
		need := req.Limit - len(out)
		items, next, err := fetch(ctx, token, size.clamp(skip+need))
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

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
