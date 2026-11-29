package store

import (
	"context"
	"database/sql"
	"errors"

	// Why: registers the "sqlite" database/sql driver (pure Go, no CGO).
	_ "modernc.org/sqlite"
)

var errNotImplemented = errors.New("not implemented")

// Open opens the SQLite database at path.
func Open(path string) (*sql.DB, error) {
	return nil, errNotImplemented
}

// Migrate applies the embedded migrations.
func Migrate(ctx context.Context, db *sql.DB) error {
	return errNotImplemented
}
