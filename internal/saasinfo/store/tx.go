package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Why: the app DSN sets _txlock=immediate, so writes start as BEGIN IMMEDIATE and a ReadOnly tx stays deferred.
func writeTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	return runTx(ctx, db, nil, fn)
}

func readTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	return runTx(ctx, db, &sql.TxOptions{ReadOnly: true}, fn)
}

func runTx(ctx context.Context, db *sql.DB, opts *sql.TxOptions, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("트랜잭션 시작 실패: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("트랜잭션 커밋 실패: %w", err)
	}
	return nil
}
