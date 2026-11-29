package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
)

const providerColumns = `id, name, category, summary, website, pricing_summary, free_tier, pricing_as_of, pricing_source_url, korea_region`

const reviewColumns = `provider_id, source_type, source_name, url, title, excerpt, sentiment, topics, published_at, verified_at`

// Store is the SQLite implementation of saasinfo.Repository.
type Store struct {
	db *sql.DB
}

// New returns a Store using db, which must already hold the app migrations.
func New(db *sql.DB) *Store {
	return &Store{db: db}
}

// ReplaceSeed deletes all saasinfo rows and inserts providers in one IMMEDIATE transaction.
func (s *Store) ReplaceSeed(ctx context.Context, providers []saasinfo.Provider) error {
	return writeTx(ctx, s.db, func(tx *sql.Tx) error {
		for _, del := range []struct{ table, stmt string }{
			{"reviews", `DELETE FROM reviews`},
			{"provider_points", `DELETE FROM provider_points`},
			{"providers", `DELETE FROM providers`},
		} {
			if _, err := tx.ExecContext(ctx, del.stmt); err != nil {
				return fmt.Errorf("%s 비우기 실패: %w", del.table, err)
			}
		}
		ins, err := prepareInserts(ctx, tx)
		if err != nil {
			return err
		}
		defer ins.close()
		for _, p := range providers {
			if err := ins.provider(ctx, p); err != nil {
				return fmt.Errorf("provider %s 저장 실패: %w", p.ID, err)
			}
		}
		return nil
	})
}

type inserts struct {
	providerStmt, pointStmt, reviewStmt *sql.Stmt
}

func prepareInserts(ctx context.Context, tx *sql.Tx) (*inserts, error) {
	ins := &inserts{}
	var err error
	if ins.providerStmt, err = tx.PrepareContext(ctx, `INSERT INTO providers (`+providerColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`); err != nil {
		return nil, fmt.Errorf("provider insert 준비 실패: %w", err)
	}
	if ins.pointStmt, err = tx.PrepareContext(ctx, `INSERT INTO provider_points (provider_id, kind, text, ord) VALUES (?, ?, ?, ?)`); err != nil {
		ins.close()
		return nil, fmt.Errorf("point insert 준비 실패: %w", err)
	}
	if ins.reviewStmt, err = tx.PrepareContext(ctx, `INSERT INTO reviews (`+reviewColumns+`, ord) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`); err != nil {
		ins.close()
		return nil, fmt.Errorf("review insert 준비 실패: %w", err)
	}
	return ins, nil
}

func (ins *inserts) close() {
	for _, st := range []*sql.Stmt{ins.providerStmt, ins.pointStmt, ins.reviewStmt} {
		if st != nil {
			_ = st.Close()
		}
	}
}

func (ins *inserts) provider(ctx context.Context, p saasinfo.Provider) error {
	if _, err := ins.providerStmt.ExecContext(ctx, p.ID, p.Name, string(p.Category), p.Summary, p.Website,
		p.PricingSummary, p.FreeTier, p.PricingAsOf, p.PricingSourceURL, p.KoreaRegion); err != nil {
		return err
	}
	for _, group := range []struct {
		kind  saasinfo.PointKind
		items []string
	}{{saasinfo.PointPro, p.Pros}, {saasinfo.PointCon, p.Cons}, {saasinfo.PointFeature, p.Features}} {
		for i, text := range group.items {
			if _, err := ins.pointStmt.ExecContext(ctx, p.ID, string(group.kind), text, i); err != nil {
				return err
			}
		}
	}
	for i, r := range p.Reviews {
		if _, err := ins.reviewStmt.ExecContext(ctx, p.ID, string(r.SourceType), r.SourceName, r.URL, r.Title, r.Excerpt,
			string(r.Sentiment), strings.Join(r.Topics, " "), r.PublishedAt, r.VerifiedAt, i); err != nil {
			return err
		}
	}
	return nil
}

// List returns provider rows ordered by id, without points or reviews.
func (s *Store) List(ctx context.Context, category saasinfo.Category) ([]saasinfo.Provider, error) {
	query := `SELECT ` + providerColumns + ` FROM providers`
	var args []any
	if category != "" {
		query += ` WHERE category = ?`
		args = append(args, string(category))
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY id`, args...)
	if err != nil {
		return nil, fmt.Errorf("provider 목록 조회 실패: %w", err)
	}
	return scanProviders(rows)
}

// Get returns one provider with points and reviews, or saasinfo.ErrNotFound.
func (s *Store) Get(ctx context.Context, id string) (saasinfo.Provider, error) {
	ps, err := s.GetMany(ctx, []string{id})
	if err != nil {
		return saasinfo.Provider{}, err
	}
	if len(ps) == 0 {
		return saasinfo.Provider{}, saasinfo.ErrNotFound
	}
	return ps[0], nil
}

// GetMany returns the existing providers among ids, ordered by id, with points and reviews.
func (s *Store) GetMany(ctx context.Context, ids []string) ([]saasinfo.Provider, error) {
	if len(ids) == 0 {
		return []saasinfo.Provider{}, nil
	}
	idList, err := jsonList(ids)
	if err != nil {
		return nil, err
	}
	var out []saasinfo.Provider
	err = readTx(ctx, s.db, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT `+providerColumns+` FROM providers WHERE id IN `+inJSONList+` ORDER BY id`, idList)
		if err != nil {
			return fmt.Errorf("provider 조회 실패: %w", err)
		}
		if out, err = scanProviders(rows); err != nil {
			return err
		}
		byID := make(map[string]*saasinfo.Provider, len(out))
		for i := range out {
			out[i].Pros, out[i].Cons, out[i].Features = []string{}, []string{}, []string{}
			out[i].Reviews = []saasinfo.Review{}
			byID[out[i].ID] = &out[i]
		}
		if err := loadPoints(ctx, tx, idList, byID); err != nil {
			return err
		}
		return loadReviews(ctx, tx, idList, byID)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func loadPoints(ctx context.Context, tx *sql.Tx, idList string, byID map[string]*saasinfo.Provider) error {
	rows, err := tx.QueryContext(ctx, `SELECT provider_id, kind, text FROM provider_points WHERE provider_id IN `+inJSONList+` ORDER BY provider_id, kind, ord`, idList)
	if err != nil {
		return fmt.Errorf("provider point 조회 실패: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var providerID, kind, text string
		if err := rows.Scan(&providerID, &kind, &text); err != nil {
			return fmt.Errorf("provider point 행 읽기 실패: %w", err)
		}
		p := byID[providerID]
		if p == nil {
			continue
		}
		switch saasinfo.PointKind(kind) {
		case saasinfo.PointPro:
			p.Pros = append(p.Pros, text)
		case saasinfo.PointCon:
			p.Cons = append(p.Cons, text)
		case saasinfo.PointFeature:
			p.Features = append(p.Features, text)
		}
	}
	return rows.Err()
}

func loadReviews(ctx context.Context, tx *sql.Tx, idList string, byID map[string]*saasinfo.Provider) error {
	rows, err := tx.QueryContext(ctx, `SELECT `+reviewColumns+` FROM reviews WHERE provider_id IN `+inJSONList+` ORDER BY provider_id, ord`, idList)
	if err != nil {
		return fmt.Errorf("review 조회 실패: %w", err)
	}
	reviews, err := scanReviews(rows)
	if err != nil {
		return err
	}
	for _, r := range reviews {
		if p := byID[r.ProviderID]; p != nil {
			p.Reviews = append(p.Reviews, r)
		}
	}
	return nil
}

// Search returns every review matching the filter, ordered by published_at DESC, provider_id, id.
// The query matches title, excerpt or topics as a literal substring, ASCII case-insensitively.
func (s *Store) Search(ctx context.Context, filter saasinfo.ReviewFilter) ([]saasinfo.Review, error) {
	pattern := "%" + escapeLike(filter.Query) + "%"
	query := `SELECT ` + reviewColumns + ` FROM reviews
		WHERE (title LIKE ? ESCAPE '\' OR excerpt LIKE ? ESCAPE '\' OR topics LIKE ? ESCAPE '\')`
	args := []any{pattern, pattern, pattern}
	if len(filter.ProviderIDs) > 0 {
		idList, err := jsonList(filter.ProviderIDs)
		if err != nil {
			return nil, err
		}
		query += ` AND provider_id IN ` + inJSONList
		args = append(args, idList)
	}
	if filter.SourceType != "" {
		query += ` AND source_type = ?`
		args = append(args, string(filter.SourceType))
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY published_at DESC, provider_id, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("review 검색 실패: %w", err)
	}
	return scanReviews(rows)
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// Why: binding the ids as one JSON array keeps every query a constant string, so no SQL is built from values.
const inJSONList = `(SELECT value FROM json_each(?))`

func jsonList(values []string) (string, error) {
	b, err := json.Marshal(values)
	if err != nil {
		return "", fmt.Errorf("id 목록 직렬화 실패: %w", err)
	}
	return string(b), nil
}

func scanProviders(rows *sql.Rows) ([]saasinfo.Provider, error) {
	defer func() { _ = rows.Close() }()
	out := []saasinfo.Provider{}
	for rows.Next() {
		var p saasinfo.Provider
		var category string
		if err := rows.Scan(&p.ID, &p.Name, &category, &p.Summary, &p.Website, &p.PricingSummary,
			&p.FreeTier, &p.PricingAsOf, &p.PricingSourceURL, &p.KoreaRegion); err != nil {
			return nil, fmt.Errorf("provider 행 읽기 실패: %w", err)
		}
		p.Category = saasinfo.Category(category)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("provider 행 순회 실패: %w", err)
	}
	return out, nil
}

func scanReviews(rows *sql.Rows) ([]saasinfo.Review, error) {
	defer func() { _ = rows.Close() }()
	out := []saasinfo.Review{}
	for rows.Next() {
		var r saasinfo.Review
		var source, sentiment, topics string
		if err := rows.Scan(&r.ProviderID, &source, &r.SourceName, &r.URL, &r.Title, &r.Excerpt,
			&sentiment, &topics, &r.PublishedAt, &r.VerifiedAt); err != nil {
			return nil, fmt.Errorf("review 행 읽기 실패: %w", err)
		}
		r.SourceType = saasinfo.SourceType(source)
		r.Sentiment = saasinfo.Sentiment(sentiment)
		r.Topics = strings.Fields(topics)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("review 행 순회 실패: %w", err)
	}
	return out, nil
}
