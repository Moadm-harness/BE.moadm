package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/sqlitedb"
)

// ErrKeyNotFound is returned when no active key matches.
var ErrKeyNotFound = errors.New("key not found")

const Module = "auth"

const schemaV1 = `
CREATE TABLE api_keys (
	id              INTEGER PRIMARY KEY,
	key_hash        TEXT NOT NULL UNIQUE,
	key_prefix      TEXT NOT NULL,
	subscription_id TEXT NOT NULL,
	label           TEXT NOT NULL,
	created_at      TEXT NOT NULL,
	revoked_at      TEXT
);
`

// Migrations creates the api_keys table. Its rows are persistent and must survive redeploys.
var Migrations = []sqlitedb.Migration{
	{Module: Module, Version: 1, SQL: schemaV1},
}

const timeLayout = time.RFC3339Nano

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

// SQLiteKeyStore stores only key hashes in the api_keys table.
type SQLiteKeyStore struct {
	db *sql.DB
}

// NewSQLiteKeyStore returns a key store using db, which must already be migrated.
func NewSQLiteKeyStore(db *sql.DB) *SQLiteKeyStore {
	return &SQLiteKeyStore{db: db}
}

// Create inserts a key and returns its id.
func (s *SQLiteKeyStore) Create(ctx context.Context, key NewKey, now time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO api_keys (key_hash, key_prefix, subscription_id, label, created_at) VALUES (?, ?, ?, ?, ?)`,
		key.Hash, key.Prefix, key.SubscriptionID, key.Label, now.UTC().Format(timeLayout))
	if err != nil {
		return 0, fmt.Errorf("API key 저장 실패: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("API key 저장 실패: %w", err)
	}
	return id, nil
}

// Revoke marks the key as revoked; revoking an already revoked key is a no-op. Unknown ids return ErrKeyNotFound.
func (s *SQLiteKeyStore) Revoke(ctx context.Context, id int64, now time.Time) error {
	return sqlitedb.WriteTx(ctx, s.db, func(tx *sql.Tx) error {
		var exists int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM api_keys WHERE id = ?`, id).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrKeyNotFound
		}
		if err != nil {
			return fmt.Errorf("API key 폐기 실패: %w", err)
		}
		_, err = tx.ExecContext(ctx, `UPDATE api_keys SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
			now.UTC().Format(timeLayout), id)
		if err != nil {
			return fmt.Errorf("API key 폐기 실패: %w", err)
		}
		return nil
	})
}

// List returns all keys ordered by id. Records hold only the display prefix, never the key or hash.
func (s *SQLiteKeyStore) List(ctx context.Context) ([]KeyRecord, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, key_prefix, subscription_id, label, created_at, revoked_at FROM api_keys ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("API key 목록 조회 실패: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []KeyRecord{}
	for rows.Next() {
		var rec KeyRecord
		var created string
		var revoked sql.NullString
		if err := rows.Scan(&rec.ID, &rec.Prefix, &rec.SubscriptionID, &rec.Label, &created, &revoked); err != nil {
			return nil, fmt.Errorf("API key 행 읽기 실패: %w", err)
		}
		if rec.CreatedAt, err = time.Parse(timeLayout, created); err != nil {
			return nil, fmt.Errorf("key %d 의 created_at 파싱 실패: %w", rec.ID, err)
		}
		if revoked.Valid {
			t, err := time.Parse(timeLayout, revoked.String)
			if err != nil {
				return nil, fmt.Errorf("key %d 의 revoked_at 파싱 실패: %w", rec.ID, err)
			}
			rec.RevokedAt = &t
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("API key 목록 조회 실패: %w", err)
	}
	return out, nil
}

// SubscriptionForKey returns the subscription id of an active key, or ErrKeyNotFound.
func (s *SQLiteKeyStore) SubscriptionForKey(ctx context.Context, keyHash string) (string, error) {
	var sub string
	err := s.db.QueryRowContext(ctx,
		`SELECT subscription_id FROM api_keys WHERE key_hash = ? AND revoked_at IS NULL`, keyHash).Scan(&sub)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrKeyNotFound
	}
	if err != nil {
		return "", fmt.Errorf("API key 조회 실패: %w", err)
	}
	return sub, nil
}
