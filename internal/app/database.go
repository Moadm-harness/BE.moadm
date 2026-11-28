package app

import (
	"context"
	"database/sql"
	"io/fs"
)

// OpenDatabase opens the SQLite file and applies migrations from fsys.
func OpenDatabase(ctx context.Context, path string, fsys fs.FS) (*sql.DB, error) {
	return nil, nil
}

// EmbeddedMigrations returns the migrations built into the binary.
func EmbeddedMigrations() fs.FS {
	return nil
}
