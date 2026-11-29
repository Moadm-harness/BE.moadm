package repository_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/app"
	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/repository"
)

var (
	idSeq = atomic.Int64{}
	at    = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := app.OpenDatabase(context.Background(), filepath.Join(t.TempDir(), "repo.db"), app.EmbeddedMigrations())
	if err != nil {
		t.Fatalf("OpenDatabase: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func newID() string {
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", idSeq.Add(1))
}

func insertAccount(t *testing.T, db *sql.DB) string {
	t.Helper()
	id := newID()
	if _, err := db.Exec(`INSERT INTO accounts (id, email, password_hash, created_at) VALUES (?, ?, 'hash', '2026-01-01T00:00:00.000Z')`,
		id, id+"@example.com"); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	return id
}

func newVersion(presetID string) preset.Version {
	id := newID()
	return preset.Version{ID: id, PresetID: presetID, SourceType: preset.SourceZip, FileName: id + ".zip", FileSize: 10, SHA256: "sum", CreatedAt: at}
}

func insertPreset(t *testing.T, r *repository.PresetRepository, sellerID string, price int64) (preset.Preset, preset.Version) {
	t.Helper()
	p := preset.Preset{ID: newID(), SellerID: sellerID, Title: "t", Description: "d", PriceKrw: price, Listed: true, CreatedAt: at, UpdatedAt: at}
	v := newVersion(p.ID)
	if err := r.InsertWithVersion(context.Background(), p, v); err != nil {
		t.Fatalf("InsertWithVersion: %v", err)
	}
	return p, v
}

func TestPresetRepository_InsertVersionAfterDelete(t *testing.T) {
	db := openDB(t)
	r := repository.NewPresetRepository(db)
	ctx := context.Background()
	seller := insertAccount(t, db)
	p, v1 := insertPreset(t, r, seller, 0)
	if _, err := r.RejectVersion(ctx, v1.ID, seller, "again", at); err != nil {
		t.Fatalf("RejectVersion: %v", err)
	}
	if err := r.SoftDelete(ctx, p.ID, seller, at); err != nil {
		t.Fatalf("SoftDelete: %v", err)
	}
	if _, err := r.InsertVersion(ctx, seller, newVersion(p.ID)); !errors.Is(err, preset.ErrNotFound) {
		t.Fatalf("InsertVersion after delete error = %v, want ErrNotFound", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM preset_versions WHERE preset_id = ?`, p.ID).Scan(&n); err != nil || n != 1 {
		t.Errorf("versions = %d (%v), want 1", n, err)
	}
}

func TestPresetRepository_InsertVersionChecksSellerAndPending(t *testing.T) {
	db := openDB(t)
	r := repository.NewPresetRepository(db)
	ctx := context.Background()
	seller, other := insertAccount(t, db), insertAccount(t, db)
	p, _ := insertPreset(t, r, seller, 0)
	if _, err := r.InsertVersion(ctx, other, newVersion(p.ID)); !errors.Is(err, preset.ErrNotFound) {
		t.Errorf("InsertVersion by another seller error = %v, want ErrNotFound", err)
	}
	if _, err := r.InsertVersion(ctx, seller, newVersion(p.ID)); !errors.Is(err, preset.ErrVersionPending) {
		t.Errorf("InsertVersion with a pending version error = %v, want ErrVersionPending", err)
	}
}

func TestPresetRepository_UpdateAndDeleteTellMissFromForbidden(t *testing.T) {
	db := openDB(t)
	r := repository.NewPresetRepository(db)
	ctx := context.Background()
	seller, other := insertAccount(t, db), insertAccount(t, db)
	p, _ := insertPreset(t, r, seller, 0)
	title := "new"
	ch := preset.Changes{Title: &title, UpdatedAt: at}

	if _, err := r.Update(ctx, p.ID, other, ch); !errors.Is(err, preset.ErrNotOwner) {
		t.Errorf("Update by another seller error = %v, want ErrNotOwner", err)
	}
	if err := r.SoftDelete(ctx, p.ID, other, at); !errors.Is(err, preset.ErrNotOwner) {
		t.Errorf("SoftDelete by another seller error = %v, want ErrNotOwner", err)
	}
	if _, err := r.Update(ctx, newID(), seller, ch); !errors.Is(err, preset.ErrNotFound) {
		t.Errorf("Update of a missing preset error = %v, want ErrNotFound", err)
	}
	if err := r.SoftDelete(ctx, p.ID, seller, at); err != nil {
		t.Fatalf("SoftDelete: %v", err)
	}
	if _, err := r.Update(ctx, p.ID, other, ch); !errors.Is(err, preset.ErrNotFound) {
		t.Errorf("Update of a deleted preset by another seller error = %v, want ErrNotFound", err)
	}
}

func TestPresetRepository_ReviewOnlyPendingOfLivePreset(t *testing.T) {
	db := openDB(t)
	r := repository.NewPresetRepository(db)
	ctx := context.Background()
	seller, admin := insertAccount(t, db), insertAccount(t, db)
	p, v := insertPreset(t, r, seller, 0)

	approved, err := r.ApproveVersion(ctx, v.ID, admin, at)
	if err != nil || approved.Status != preset.StatusApproved || approved.ReviewedBy != admin {
		t.Fatalf("ApproveVersion = %+v, %v", approved, err)
	}
	if got, _ := r.FindByID(ctx, p.ID); got.ApprovedVersionID != v.ID || !got.Public() {
		t.Errorf("preset after approve = %+v, want public with approved version %s", got, v.ID)
	}
	if _, err := r.RejectVersion(ctx, v.ID, admin, "late", at); !errors.Is(err, preset.ErrVersionNotPending) {
		t.Errorf("RejectVersion of an approved version error = %v, want ErrVersionNotPending", err)
	}
	if _, err := r.ApproveVersion(ctx, newID(), admin, at); !errors.Is(err, preset.ErrVersionNotFound) {
		t.Errorf("ApproveVersion of a missing version error = %v, want ErrVersionNotFound", err)
	}

	q, w := insertPreset(t, r, seller, 0)
	if err := r.SoftDelete(ctx, q.ID, seller, at); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ApproveVersion(ctx, w.ID, admin, at); !errors.Is(err, preset.ErrVersionNotFound) {
		t.Errorf("ApproveVersion on a deleted preset error = %v, want ErrVersionNotFound", err)
	}
}

func TestPresetRepository_LatestVersionTieUsesInsertOrder(t *testing.T) {
	db := openDB(t)
	r := repository.NewPresetRepository(db)
	ctx := context.Background()
	seller := insertAccount(t, db)
	p := preset.Preset{ID: newID(), SellerID: seller, Title: "t", Description: "d", Listed: true, CreatedAt: at, UpdatedAt: at}
	v1 := newVersion(p.ID)
	v1.ID = "ffffffff" + v1.ID[8:]
	if err := r.InsertWithVersion(ctx, p, v1); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RejectVersion(ctx, v1.ID, seller, "again", at); err != nil {
		t.Fatal(err)
	}
	v2 := newVersion(p.ID)
	if v2.ID >= v1.ID {
		t.Fatalf("fixture: the second version id must sort before the first")
	}
	d, err := r.InsertVersion(ctx, seller, v2)
	if err != nil {
		t.Fatalf("InsertVersion: %v", err)
	}
	if d.Latest.ID != v2.ID || d.Latest.Status != preset.StatusPending {
		t.Errorf("latest = %+v, want the second version inserted at the same time", d.Latest)
	}
	list, err := r.ListBySeller(ctx, seller, preset.Page{Limit: 10})
	if err != nil || len(list) != 1 || list[0].Latest.ID != v2.ID {
		t.Errorf("ListBySeller latest = %+v, %v, want %s", list, err, v2.ID)
	}
}

func TestPresetRepository_ApprovedVersionMustBelongToPreset(t *testing.T) {
	db := openDB(t)
	r := repository.NewPresetRepository(db)
	seller := insertAccount(t, db)
	p, _ := insertPreset(t, r, seller, 0)
	_, other := insertPreset(t, r, seller, 0)
	if _, err := db.Exec(`UPDATE presets SET approved_version_id = ? WHERE id = ?`, other.ID, p.ID); err == nil {
		t.Errorf("a preset could point to a version of another preset")
	}
}
