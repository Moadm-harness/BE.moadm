package sqlitedb

import (
	"context"
	"database/sql"
	"errors"

	_ "modernc.org/sqlite"
)

var ErrSchemaTooNew = errors.New("database schema is newer than code")

type Migration struct {
	Module  string
	Version int
	SQL     string
}

func Open(path string) (*sql.DB, error) {
	return nil, nil
}

func Migrate(ctx context.Context, db *sql.DB, migrations []Migration) error {
	return nil
}

func WriteTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	return nil
}

func ReadTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	return nil
}
