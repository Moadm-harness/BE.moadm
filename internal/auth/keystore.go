package auth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

var ErrKeyNotFound = errors.New("key not found")

var Migrations []sqlitedb.Migration

type KeyStore interface {
	SubscriptionForKey(ctx context.Context, keyHash string) (string, error)
}

type NewKey struct {
	Hash           string
	Prefix         string
	SubscriptionID string
	Label          string
}

type KeyRecord struct {
	ID             int64
	Prefix         string
	SubscriptionID string
	Label          string
	CreatedAt      time.Time
	RevokedAt      *time.Time
}

type SQLiteKeyStore struct {
	db *sql.DB
}

func NewSQLiteKeyStore(db *sql.DB) *SQLiteKeyStore {
	return nil
}

func (s *SQLiteKeyStore) Create(ctx context.Context, key NewKey, now time.Time) (int64, error) {
	return 0, nil
}

func (s *SQLiteKeyStore) Revoke(ctx context.Context, id int64, now time.Time) error {
	return nil
}

func (s *SQLiteKeyStore) List(ctx context.Context) ([]KeyRecord, error) {
	return nil, nil
}

func (s *SQLiteKeyStore) SubscriptionForKey(ctx context.Context, keyHash string) (string, error) {
	return "", nil
}
