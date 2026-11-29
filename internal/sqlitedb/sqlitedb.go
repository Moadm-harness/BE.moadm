package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

// ErrSchemaTooNew is returned by Migrate when the database holds a newer module version than the code.
var ErrSchemaTooNew = errors.New("database schema is newer than code")

const maxConns = 4

type Migration struct {
	Module  string
	Version int
	SQL     string
}

// Open creates missing parent directories and opens the SQLite database at path.
func Open(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("DB 경로 %q 해석 실패: %w", path, err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return nil, fmt.Errorf("%q 의 DB 디렉터리 생성 실패: %w", abs, err)
	}
	db, err := sql.Open("sqlite", dsn(abs))
	if err != nil {
		return nil, fmt.Errorf("DB %q 열기 실패: %w", abs, err)
	}
	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(maxConns)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("DB %q 열기 실패: %w", abs, err)
	}
	return db, nil
}

// Why: busy_timeout must come first so that switching to WAL waits for a concurrent opener.
// Write transactions use _txlock=immediate; ReadTx opts out with ReadOnly.
func dsn(abs string) string {
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return "file://" + escapePath(p) +
		"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_txlock=immediate"
}

func escapePath(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch c {
		case '%', '?', '#', ' ', '&', '=':
			fmt.Fprintf(&b, "%%%02X", c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

const createMigrationsTable = `CREATE TABLE IF NOT EXISTS schema_migrations (
	module  TEXT PRIMARY KEY,
	version INTEGER NOT NULL
)`

// Migrate applies, per module, every migration newer than the version recorded in schema_migrations.
func Migrate(ctx context.Context, db *sql.DB, migrations []Migration) error {
	byModule := map[string][]Migration{}
	for _, m := range migrations {
		byModule[m.Module] = append(byModule[m.Module], m)
	}
	modules := make([]string, 0, len(byModule))
	for name := range byModule {
		modules = append(modules, name)
	}
	sort.Strings(modules)

	return WriteTx(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, createMigrationsTable); err != nil {
			return fmt.Errorf("schema_migrations 생성 실패: %w", err)
		}
		for _, module := range modules {
			if err := migrateModule(ctx, tx, module, byModule[module]); err != nil {
				return err
			}
		}
		return nil
	})
}

func migrateModule(ctx context.Context, tx *sql.Tx, module string, ms []Migration) error {
	sort.Slice(ms, func(i, j int) bool { return ms[i].Version < ms[j].Version })
	var current int
	err := tx.QueryRowContext(ctx, `SELECT version FROM schema_migrations WHERE module = ?`, module).Scan(&current)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s 의 schema 버전 읽기 실패: %w", module, err)
	}
	latest := ms[len(ms)-1].Version
	if current > latest {
		return fmt.Errorf("module %s: DB 버전 %d 가 코드 버전 %d 보다 높음: %w", module, current, latest, ErrSchemaTooNew)
	}
	for _, m := range ms {
		if m.Version <= current {
			continue
		}
		if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
			return fmt.Errorf("migration %s v%d 적용 실패: %w", module, m.Version, err)
		}
		current = m.Version
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO schema_migrations (module, version) VALUES (?, ?)
		 ON CONFLICT(module) DO UPDATE SET version = excluded.version`, module, current)
	if err != nil {
		return fmt.Errorf("%s 의 schema 버전 기록 실패: %w", module, err)
	}
	return nil
}

// WriteTx runs fn in a BEGIN IMMEDIATE transaction and commits when fn returns nil.
func WriteTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	return runTx(ctx, db, nil, fn)
}

// ReadTx runs fn in a deferred read transaction so multi-query reads see one snapshot.
func ReadTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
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
