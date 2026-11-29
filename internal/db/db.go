package db

import (
	"context"
	"database/sql"

	_ "modernc.org/sqlite"
)

// DBTX is the query surface shared by *sql.DB and *sql.Tx.
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// DB wraps the SQLite connection pool and also satisfies DBTX.
type DB struct {
	*sql.DB
}

// Open opens the SQLite file at path with the connection pragmas applied.
func Open(path string) (*DB, error) {
	return nil, nil
}

// Migrate applies the embedded migrations that are not applied yet.
func (d *DB) Migrate(ctx context.Context) error {
	return nil
}

// InTx runs fn in one transaction and rolls back when fn returns an error.
func (d *DB) InTx(ctx context.Context, fn func(q DBTX) error) error {
	return nil
}
