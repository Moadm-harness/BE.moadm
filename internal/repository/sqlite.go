package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

type rowScanner interface {
	Scan(dest ...any) error
}

const uniqueFailedPrefix = "UNIQUE constraint failed: "

func isUniqueViolation(err error) bool {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return false
	}
	return se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || se.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
}

// Why: SQLite names the columns, not the index, of a failed unique constraint, so the column list tells the constraints apart.
func isUniqueViolationOn(err error, columns ...string) bool {
	if !isUniqueViolation(err) {
		return false
	}
	_, failed, ok := strings.Cut(err.Error(), uniqueFailedPrefix)
	if !ok {
		return false
	}
	if i := strings.LastIndex(failed, " ("); i >= 0 {
		failed = failed[:i]
	}
	return failed == strings.Join(columns, ", ")
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func parseTime(column, value string) (time.Time, error) {
	t, err := clock.Parse(value)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse %s: %w", column, err)
	}
	return t, nil
}

func rollback(tx *sql.Tx, err *error) {
	if *err != nil {
		_ = tx.Rollback()
	}
}
