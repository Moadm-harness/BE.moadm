package store

import (
	"context"
	"database/sql"

	"github.com/Moadm-harness/BE.moadm/internal/saasinfo"
	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

const Module = "saasinfo"

var Migrations []sqlitedb.Migration

type Store struct {
	db *sql.DB
}

func New(db *sql.DB) *Store {
	return nil
}

func (s *Store) ReplaceSeed(ctx context.Context, providers []saasinfo.Provider) error {
	return nil
}

func (s *Store) List(ctx context.Context, category saasinfo.Category) ([]saasinfo.Provider, error) {
	return nil, nil
}

func (s *Store) Get(ctx context.Context, id string) (saasinfo.Provider, error) {
	return saasinfo.Provider{}, nil
}

func (s *Store) GetMany(ctx context.Context, ids []string) ([]saasinfo.Provider, error) {
	return nil, nil
}

func (s *Store) Search(ctx context.Context, filter saasinfo.ReviewFilter) ([]saasinfo.Review, error) {
	return nil, nil
}
