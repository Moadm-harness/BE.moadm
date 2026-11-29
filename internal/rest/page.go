package rest

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
)

const (
	defaultPageLimit = 20
	maxPageLimit     = 100
	cursorSeparator  = "|"
)

// Why: r.URL.Query drops a pair it cannot decode, which would turn a broken cursor into "first page" instead of 400.
func queryFrom(r *http.Request) (url.Values, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, httpx.ErrInvalidRequest
	}
	return q, nil
}

func pageFrom(r *http.Request) (preset.Page, error) {
	q, err := queryFrom(r)
	if err != nil {
		return preset.Page{}, err
	}
	return pageFromQuery(q)
}

func pageFromQuery(q url.Values) (preset.Page, error) {
	page := preset.Page{Limit: defaultPageLimit}
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > maxPageLimit {
			return preset.Page{}, httpx.ErrInvalidRequest
		}
		page.Limit = n
	}
	if q.Has("cursor") {
		c, ok := decodeCursor(q.Get("cursor"))
		if !ok {
			return preset.Page{}, httpx.ErrInvalidRequest
		}
		page.After = &c
	}
	return page, nil
}

func encodeCursor(c *preset.Cursor) *string {
	if c == nil {
		return nil
	}
	s := base64.RawURLEncoding.EncodeToString([]byte(clock.Format(c.CreatedAt) + cursorSeparator + c.ID))
	return &s
}

func decodeCursor(raw string) (preset.Cursor, bool) {
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return preset.Cursor{}, false
	}
	stamp, id, ok := strings.Cut(string(data), cursorSeparator)
	if !ok || !token.IsUUID(id) {
		return preset.Cursor{}, false
	}
	at, err := clock.Parse(stamp)
	if err != nil {
		return preset.Cursor{}, false
	}
	return preset.Cursor{CreatedAt: at, ID: id}, true
}
