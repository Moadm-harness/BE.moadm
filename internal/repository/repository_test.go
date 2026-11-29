package repository_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/repository"
)

var baseTime = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// openDB takes the temp dir first and registers Close second, so Close runs before the dir is removed (Windows keeps open files locked).
func openDB(t *testing.T) *sql.DB {
	t.Helper()
	dir := t.TempDir()
	db, err := app.OpenDatabase(context.Background(), filepath.Join(dir, "repo.db"), app.EmbeddedMigrations())
	if err != nil {
		t.Fatalf("OpenDatabase: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func createAccount(t *testing.T, repo *repository.AccountRepository, id, email string) account.Account {
	t.Helper()
	a := account.Account{ID: id, Email: email, PasswordHash: "hash", CreatedAt: baseTime}
	if err := repo.Create(context.Background(), a); err != nil {
		t.Fatalf("Create(%s): %v", email, err)
	}
	return a
}

func accountID(n int) string {
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
}

func newKit(id, accountID string) kit.Kit {
	return kit.Kit{
		ID:        id,
		AccountID: accountID,
		Name:      "kit " + id,
		Answers:   survey.Answers{"tool": {"claude"}},
		Composition: survey.Composition{
			Tool:          "claude",
			SurveyVersion: "test-1",
			Fragments:     []survey.ComposedFragment{},
			AppliedRules:  []survey.AppliedRule{},
			Warnings:      []string{},
		},
		Version:   1,
		CreatedAt: baseTime,
		UpdatedAt: baseTime,
	}
}

func count(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func TestQR03_AccountRepository_UniqueViolationIsSentinel(t *testing.T) {
	db := openDB(t)
	repo := repository.NewAccountRepository(db)
	createAccount(t, repo, accountID(1), "dup@example.com")

	err := repo.Create(context.Background(), account.Account{ID: accountID(2), Email: "dup@example.com", PasswordHash: "h", CreatedAt: baseTime})
	if !errors.Is(err, account.ErrEmailTaken) {
		t.Errorf("Create with a taken email = %v, want account.ErrEmailTaken", err)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM accounts`); n != 1 {
		t.Errorf("accounts rows = %d, want 1", n)
	}

	found, err := repo.FindByEmail(context.Background(), "dup@example.com")
	if err != nil || found.ID != accountID(1) {
		t.Errorf("FindByEmail = %+v, %v, want the first account", found, err)
	}
	if _, err := repo.FindByEmail(context.Background(), "nobody@example.com"); !errors.Is(err, account.ErrNotFound) {
		t.Errorf("FindByEmail(unknown) = %v, want account.ErrNotFound", err)
	}
}

func TestQR03_KitRepository_FiftyKitLimit(t *testing.T) {
	db := openDB(t)
	accounts := repository.NewAccountRepository(db)
	kits := repository.NewKitRepository(db)
	createAccount(t, accounts, accountID(1), "limit@example.com")
	createAccount(t, accounts, accountID(2), "other@example.com")
	ctx := context.Background()

	for i := range kit.MaxPerAccount {
		if err := kits.Insert(ctx, newKit(fmt.Sprintf("kit-%02d", i), accountID(1)), kit.MaxPerAccount); err != nil {
			t.Fatalf("Insert #%d: %v", i+1, err)
		}
	}
	if err := kits.Insert(ctx, newKit("kit-over", accountID(1)), kit.MaxPerAccount); !errors.Is(err, kit.ErrLimitExceeded) {
		t.Errorf("Insert #51 = %v, want kit.ErrLimitExceeded", err)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM kits WHERE account_id = ?`, accountID(1)); n != kit.MaxPerAccount {
		t.Errorf("kits for the account = %d, want %d", n, kit.MaxPerAccount)
	}

	if err := kits.Insert(ctx, newKit("kit-other", accountID(2)), kit.MaxPerAccount); err != nil {
		t.Errorf("another account's first kit: %v, want it unaffected by the limit", err)
	}

	if err := kits.Delete(ctx, "kit-00", accountID(1)); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := kits.Insert(ctx, newKit("kit-again", accountID(1)), kit.MaxPerAccount); err != nil {
		t.Errorf("Insert after a delete: %v, want room for one more", err)
	}
}

func TestQR03_KitRepository_OwnerScopedLookup(t *testing.T) {
	db := openDB(t)
	accounts := repository.NewAccountRepository(db)
	kits := repository.NewKitRepository(db)
	createAccount(t, accounts, accountID(1), "owner@example.com")
	createAccount(t, accounts, accountID(2), "stranger@example.com")
	ctx := context.Background()
	if err := kits.Insert(ctx, newKit("kit-1", accountID(1)), kit.MaxPerAccount); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	if _, err := kits.FindByIDAndAccount(ctx, "kit-1", accountID(2)); !errors.Is(err, kit.ErrNotFound) {
		t.Errorf("FindByIDAndAccount(other account) = %v, want kit.ErrNotFound", err)
	}
	if err := kits.Delete(ctx, "kit-1", accountID(2)); !errors.Is(err, kit.ErrNotFound) {
		t.Errorf("Delete(other account) = %v, want kit.ErrNotFound", err)
	}
	got, err := kits.FindByIDAndAccount(ctx, "kit-1", accountID(1))
	if err != nil || got.ID != "kit-1" {
		t.Errorf("FindByIDAndAccount(owner) = %+v, %v", got, err)
	}
}

func newKey(accountID, hash string) account.Key {
	return account.Key{AccountID: accountID, Hash: hash, Ciphertext: []byte("cipher-" + hash), Prefix: "mk_" + hash[:3], CreatedAt: baseTime}
}

func TestQR03_AccountKeyRepository_GetOrCreateKeepsOneRow(t *testing.T) {
	db := openDB(t)
	createAccount(t, repository.NewAccountRepository(db), accountID(1), "key@example.com")
	keys := repository.NewAccountKeyRepository(db)
	ctx := context.Background()

	first, err := keys.GetOrCreate(ctx, newKey(accountID(1), "aaa111"))
	if err != nil {
		t.Fatalf("GetOrCreate #1: %v", err)
	}
	second, err := keys.GetOrCreate(ctx, newKey(accountID(1), "bbb222"))
	if err != nil {
		t.Fatalf("GetOrCreate #2: %v", err)
	}
	if first.Hash != "aaa111" || second.Hash != "aaa111" {
		t.Errorf("hashes = %q then %q, want the first candidate kept both times", first.Hash, second.Hash)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM account_keys`); n != 1 {
		t.Errorf("account_keys rows = %d, want 1", n)
	}
}

func TestQR03_AccountKeyRepository_ConcurrentGetOrCreateKeepsOneRow(t *testing.T) {
	db := openDB(t)
	createAccount(t, repository.NewAccountRepository(db), accountID(1), "race@example.com")
	keys := repository.NewAccountKeyRepository(db)

	const workers = 8
	hashes := make([]string, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			k, err := keys.GetOrCreate(context.Background(), newKey(accountID(1), fmt.Sprintf("hash%02d", i)))
			hashes[i], errs[i] = k.Hash, err
		}()
	}
	close(start)
	wg.Wait()

	for i := range workers {
		if errs[i] != nil {
			t.Fatalf("worker %d: %v", i, errs[i])
		}
		if hashes[i] != hashes[0] {
			t.Errorf("worker %d got key %q, worker 0 got %q, want one shared key", i, hashes[i], hashes[0])
		}
	}
	if n := count(t, db, `SELECT COUNT(*) FROM account_keys`); n != 1 {
		t.Errorf("account_keys rows = %d, want 1", n)
	}
}

func TestQR03_AccountKeyRepository_ReplaceAndDelete(t *testing.T) {
	db := openDB(t)
	createAccount(t, repository.NewAccountRepository(db), accountID(1), "swap@example.com")
	keys := repository.NewAccountKeyRepository(db)
	ctx := context.Background()

	if _, err := keys.FindByAccount(ctx, accountID(1)); !errors.Is(err, account.ErrKeyNotFound) {
		t.Errorf("FindByAccount before any key = %v, want account.ErrKeyNotFound", err)
	}
	if err := keys.Replace(ctx, newKey(accountID(1), "old000")); err != nil {
		t.Fatalf("Replace #1: %v", err)
	}
	if err := keys.Replace(ctx, newKey(accountID(1), "new111")); err != nil {
		t.Fatalf("Replace #2: %v", err)
	}
	if _, err := keys.FindAccountIDByHash(ctx, "old000"); !errors.Is(err, account.ErrKeyNotFound) {
		t.Errorf("old key lookup = %v, want account.ErrKeyNotFound", err)
	}
	if id, err := keys.FindAccountIDByHash(ctx, "new111"); err != nil || id != accountID(1) {
		t.Errorf("new key lookup = %q, %v, want the account", id, err)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM account_keys`); n != 1 {
		t.Errorf("account_keys rows = %d, want 1", n)
	}

	for range 2 {
		if err := keys.Delete(ctx, accountID(1)); err != nil {
			t.Errorf("Delete: %v, want success even when no key remains", err)
		}
	}
}
