package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

const (
	presetColumns  = `p.id, p.seller_id, p.title, p.description, p.price_krw, p.listed, p.approved_version_id, p.created_at, p.updated_at, p.deleted_at`
	versionColumns = `v.id, v.preset_id, v.source_type, v.repo_url, v.repo_ref, v.file_name, v.file_size, v.sha256, v.status, v.reject_reason, v.reviewed_by, v.reviewed_at, v.created_at`
	publicFilter   = `p.deleted_at IS NULL AND p.listed = 1 AND p.approved_version_id IS NOT NULL`

	// Why: version IDs are random, so rowid (insert order) breaks a tie between versions made in the same millisecond.
	latestVersionJoin = `JOIN preset_versions v ON v.id = (
	     SELECT lv.id FROM preset_versions lv WHERE lv.preset_id = p.id ORDER BY lv.created_at DESC, lv.rowid DESC LIMIT 1)`

	selectDetail = `SELECT ` + presetColumns + `, ` + versionColumns + ` FROM presets p ` + latestVersionJoin

	listPublicFirst = `SELECT ` + presetColumns + ` FROM presets p WHERE ` + publicFilter + `
	     ORDER BY p.created_at DESC, p.id DESC LIMIT ?`
	listPublicAfter = `SELECT ` + presetColumns + ` FROM presets p WHERE ` + publicFilter + `
	     AND (p.created_at, p.id) < (?, ?) ORDER BY p.created_at DESC, p.id DESC LIMIT ?`
	listSellerFirst = selectDetail + ` WHERE p.seller_id = ? AND p.deleted_at IS NULL
	     ORDER BY p.created_at DESC, p.id DESC LIMIT ?`
	listSellerAfter = selectDetail + ` WHERE p.seller_id = ? AND p.deleted_at IS NULL
	     AND (p.created_at, p.id) < (?, ?) ORDER BY p.created_at DESC, p.id DESC LIMIT ?`
	listVersionsFirst = `SELECT ` + versionColumns + ` FROM preset_versions v JOIN presets p ON p.id = v.preset_id
	     WHERE v.status = ? AND p.deleted_at IS NULL ORDER BY v.created_at DESC, v.id DESC LIMIT ?`
	listVersionsAfter = `SELECT ` + versionColumns + ` FROM preset_versions v JOIN presets p ON p.id = v.preset_id
	     WHERE v.status = ? AND p.deleted_at IS NULL AND (v.created_at, v.id) < (?, ?)
	     ORDER BY v.created_at DESC, v.id DESC LIMIT ?`

	insertVersionSQL = `INSERT INTO preset_versions
	     (id, preset_id, source_type, repo_url, repo_ref, file_name, file_size, sha256, status, reject_reason, reviewed_by, reviewed_at, created_at)
	     VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL, NULL, ?)`
	reviewUpdateSQL = `UPDATE preset_versions SET status = ?, reject_reason = ?, reviewed_by = ?, reviewed_at = ?
	     WHERE id = ? AND status = 'pending' AND preset_id IN (SELECT id FROM presets WHERE deleted_at IS NULL)
	     RETURNING preset_id`
)

// PresetRepository stores presets and preset versions in SQLite.
type PresetRepository struct {
	db *sql.DB
}

// NewPresetRepository returns a repository backed by db.
func NewPresetRepository(db *sql.DB) *PresetRepository {
	return &PresetRepository{db: db}
}

// InsertWithVersion stores a new preset and its first pending version together.
func (r *PresetRepository) InsertWithVersion(ctx context.Context, p preset.Preset, v preset.Version) (err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin insert preset: %w", err)
	}
	defer rollback(tx, &err)
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO presets (id, seller_id, title, description, price_krw, listed, approved_version_id, created_at, updated_at, deleted_at)
		 VALUES (?, ?, ?, ?, ?, ?, NULL, ?, ?, NULL)`,
		p.ID, p.SellerID, p.Title, p.Description, p.PriceKrw, boolInt(p.Listed), clock.Format(p.CreatedAt), clock.Format(p.UpdatedAt)); err != nil {
		return fmt.Errorf("insert preset: %w", err)
	}
	if err = insertVersion(ctx, tx, v); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit insert preset: %w", err)
	}
	return nil
}

// InsertVersion adds a pending version to a preset that sellerID owns and that is not deleted.
// A missing or deleted preset gives preset.ErrNotFound; another pending version gives preset.ErrVersionPending.
func (r *PresetRepository) InsertVersion(ctx context.Context, sellerID string, v preset.Version) (_ preset.Detail, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return preset.Detail{}, fmt.Errorf("begin insert version: %w", err)
	}
	defer rollback(tx, &err)
	var n int
	if err = tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM presets WHERE id = ? AND seller_id = ? AND deleted_at IS NULL`, v.PresetID, sellerID).Scan(&n); err != nil {
		return preset.Detail{}, fmt.Errorf("check preset for version: %w", err)
	}
	if n == 0 {
		err = preset.ErrNotFound
		return preset.Detail{}, err
	}
	if err = insertVersion(ctx, tx, v); err != nil {
		return preset.Detail{}, err
	}
	d, err := scanDetail(tx.QueryRowContext(ctx, selectDetail+` WHERE p.id = ?`, v.PresetID))
	if err != nil {
		return preset.Detail{}, err
	}
	if err = tx.Commit(); err != nil {
		return preset.Detail{}, fmt.Errorf("commit insert version: %w", err)
	}
	return d, nil
}

// Update applies ch to a preset that sellerID owns and returns it with its newest version.
func (r *PresetRepository) Update(ctx context.Context, id, sellerID string, ch preset.Changes) (_ preset.Detail, err error) {
	var listed any
	if ch.Listed != nil {
		listed = boolInt(*ch.Listed)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return preset.Detail{}, fmt.Errorf("begin update preset: %w", err)
	}
	defer rollback(tx, &err)
	res, err := tx.ExecContext(ctx,
		`UPDATE presets SET
		     title = COALESCE(?, title),
		     description = COALESCE(?, description),
		     price_krw = COALESCE(?, price_krw),
		     listed = COALESCE(?, listed),
		     updated_at = ?
		 WHERE id = ? AND seller_id = ? AND deleted_at IS NULL`,
		ch.Title, ch.Description, ch.PriceKrw, listed, clock.Format(ch.UpdatedAt), id, sellerID)
	if err = changedOne(ctx, tx, res, err, id, sellerID); err != nil {
		return preset.Detail{}, err
	}
	d, err := scanDetail(tx.QueryRowContext(ctx, selectDetail+` WHERE p.id = ?`, id))
	if err != nil {
		return preset.Detail{}, err
	}
	if err = tx.Commit(); err != nil {
		return preset.Detail{}, fmt.Errorf("commit update preset: %w", err)
	}
	return d, nil
}

// SoftDelete marks a preset that sellerID owns as deleted. Its files and purchases stay.
func (r *PresetRepository) SoftDelete(ctx context.Context, id, sellerID string, at time.Time) (err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete preset: %w", err)
	}
	defer rollback(tx, &err)
	stamp := clock.Format(at)
	res, err := tx.ExecContext(ctx,
		`UPDATE presets SET deleted_at = ?, updated_at = ? WHERE id = ? AND seller_id = ? AND deleted_at IS NULL`,
		stamp, stamp, id, sellerID)
	if err = changedOne(ctx, tx, res, err, id, sellerID); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit delete preset: %w", err)
	}
	return nil
}

// ApproveVersion approves a pending version and makes it the approved version of its preset.
func (r *PresetRepository) ApproveVersion(ctx context.Context, versionID, reviewerID string, at time.Time) (preset.Version, error) {
	return r.review(ctx, versionID, reviewerID, preset.StatusApproved, "", at)
}

// RejectVersion rejects a pending version with reason.
func (r *PresetRepository) RejectVersion(ctx context.Context, versionID, reviewerID, reason string, at time.Time) (preset.Version, error) {
	return r.review(ctx, versionID, reviewerID, preset.StatusRejected, reason, at)
}

func (r *PresetRepository) review(ctx context.Context, versionID, reviewerID string, status preset.Status, reason string, at time.Time) (_ preset.Version, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return preset.Version{}, fmt.Errorf("begin review version: %w", err)
	}
	defer rollback(tx, &err)
	stamp := clock.Format(at)
	var presetID string
	err = tx.QueryRowContext(ctx, reviewUpdateSQL, string(status), nullable(reason), reviewerID, stamp, versionID).Scan(&presetID)
	if errors.Is(err, sql.ErrNoRows) {
		err = reviewMiss(ctx, tx, versionID)
		return preset.Version{}, err
	}
	if err != nil {
		return preset.Version{}, fmt.Errorf("review version: %w", err)
	}
	if status == preset.StatusApproved {
		if _, err = tx.ExecContext(ctx, `UPDATE presets SET approved_version_id = ?, updated_at = ? WHERE id = ?`,
			versionID, stamp, presetID); err != nil {
			return preset.Version{}, fmt.Errorf("set approved version: %w", err)
		}
	}
	v, err := scanVersion(tx.QueryRowContext(ctx, `SELECT `+versionColumns+` FROM preset_versions v WHERE v.id = ?`, versionID))
	if err != nil {
		return preset.Version{}, err
	}
	if err = tx.Commit(); err != nil {
		return preset.Version{}, fmt.Errorf("commit review version: %w", err)
	}
	return v, nil
}

// FindByID returns the preset with id, deleted or not, or preset.ErrNotFound.
func (r *PresetRepository) FindByID(ctx context.Context, id string) (preset.Preset, error) {
	return scanPreset(r.db.QueryRowContext(ctx, `SELECT `+presetColumns+` FROM presets p WHERE p.id = ?`, id))
}

// FindPublic returns the preset only when it is public, otherwise preset.ErrNotFound.
func (r *PresetRepository) FindPublic(ctx context.Context, id string) (preset.Preset, error) {
	return scanPreset(r.db.QueryRowContext(ctx, `SELECT `+presetColumns+` FROM presets p WHERE p.id = ? AND `+publicFilter, id))
}

// HasPendingVersion reports whether the preset has a version waiting for review.
func (r *PresetRepository) HasPendingVersion(ctx context.Context, presetID string) (bool, error) {
	var n int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM preset_versions WHERE preset_id = ? AND status = 'pending'`, presetID).Scan(&n); err != nil {
		return false, fmt.Errorf("check pending version: %w", err)
	}
	return n > 0, nil
}

// FindReviewVersion returns a version of a preset that is not deleted, or preset.ErrVersionNotFound.
func (r *PresetRepository) FindReviewVersion(ctx context.Context, versionID string) (preset.Version, error) {
	return scanVersion(r.db.QueryRowContext(ctx,
		`SELECT `+versionColumns+` FROM preset_versions v JOIN presets p ON p.id = v.preset_id
		 WHERE v.id = ? AND p.deleted_at IS NULL`, versionID))
}

// FindVersionOf returns versionID when it belongs to presetID, or preset.ErrVersionNotFound.
func (r *PresetRepository) FindVersionOf(ctx context.Context, presetID, versionID string) (preset.Version, error) {
	return scanVersion(r.db.QueryRowContext(ctx,
		`SELECT `+versionColumns+` FROM preset_versions v WHERE v.id = ? AND v.preset_id = ?`, versionID, presetID))
}

// ListPublic returns public presets, newest first.
func (r *PresetRepository) ListPublic(ctx context.Context, page preset.Page) ([]preset.Preset, error) {
	var rows *sql.Rows
	var err error
	if page.After == nil {
		rows, err = r.db.QueryContext(ctx, listPublicFirst, page.Limit)
	} else {
		rows, err = r.db.QueryContext(ctx, listPublicAfter, clock.Format(page.After.CreatedAt), page.After.ID, page.Limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list public presets: %w", err)
	}
	return collect(rows, scanPreset)
}

// ListBySeller returns the seller's presets that are not deleted, newest first, each with its newest version.
func (r *PresetRepository) ListBySeller(ctx context.Context, sellerID string, page preset.Page) ([]preset.Detail, error) {
	var rows *sql.Rows
	var err error
	if page.After == nil {
		rows, err = r.db.QueryContext(ctx, listSellerFirst, sellerID, page.Limit)
	} else {
		rows, err = r.db.QueryContext(ctx, listSellerAfter, sellerID, clock.Format(page.After.CreatedAt), page.After.ID, page.Limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list seller presets: %w", err)
	}
	return collect(rows, scanDetail)
}

// ListVersions returns versions with status whose preset is not deleted, newest first.
func (r *PresetRepository) ListVersions(ctx context.Context, status preset.Status, page preset.Page) ([]preset.Version, error) {
	var rows *sql.Rows
	var err error
	if page.After == nil {
		rows, err = r.db.QueryContext(ctx, listVersionsFirst, string(status), page.Limit)
	} else {
		rows, err = r.db.QueryContext(ctx, listVersionsAfter, string(status), clock.Format(page.After.CreatedAt), page.After.ID, page.Limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list preset versions: %w", err)
	}
	return collect(rows, scanVersion)
}

func insertVersion(ctx context.Context, tx *sql.Tx, v preset.Version) error {
	_, err := tx.ExecContext(ctx, insertVersionSQL,
		v.ID, v.PresetID, string(v.SourceType), nullable(v.RepoURL), nullable(v.RepoRef), v.FileName, v.FileSize, v.SHA256,
		string(preset.StatusPending), clock.Format(v.CreatedAt))
	if isUniqueViolationOn(err, "preset_versions.preset_id") {
		return preset.ErrVersionPending
	}
	if err != nil {
		return fmt.Errorf("insert preset version: %w", err)
	}
	return nil
}

// Why: a conditional UPDATE that changed no row cannot say why, so the row is read again to pick 404 or 403.
func changedOne(ctx context.Context, tx *sql.Tx, res sql.Result, execErr error, id, sellerID string) error {
	if execErr != nil {
		return fmt.Errorf("update preset: %w", execErr)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update preset rows: %w", err)
	}
	if n > 0 {
		return nil
	}
	var owner string
	var deleted sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT seller_id, deleted_at FROM presets WHERE id = ?`, id).Scan(&owner, &deleted)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return preset.ErrNotFound
	case err != nil:
		return fmt.Errorf("read preset owner: %w", err)
	case deleted.Valid:
		return preset.ErrNotFound
	case owner != sellerID:
		return preset.ErrNotOwner
	}
	return fmt.Errorf("update preset %s: no row changed", id)
}

func reviewMiss(ctx context.Context, tx *sql.Tx, versionID string) error {
	var status string
	var deleted sql.NullString
	err := tx.QueryRowContext(ctx,
		`SELECT v.status, p.deleted_at FROM preset_versions v JOIN presets p ON p.id = v.preset_id WHERE v.id = ?`,
		versionID).Scan(&status, &deleted)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return preset.ErrVersionNotFound
	case err != nil:
		return fmt.Errorf("read version status: %w", err)
	case deleted.Valid:
		return preset.ErrVersionNotFound
	}
	return preset.ErrVersionNotPending
}

func collect[T any](rows *sql.Rows, scan func(rowScanner) (T, error)) ([]T, error) {
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}

type presetRow struct {
	p                 preset.Preset
	listed            int
	approved, deleted sql.NullString
	created, updated  string
}

func (r *presetRow) dest() []any {
	return []any{&r.p.ID, &r.p.SellerID, &r.p.Title, &r.p.Description, &r.p.PriceKrw, &r.listed, &r.approved, &r.created, &r.updated, &r.deleted}
}

func (r *presetRow) value() (preset.Preset, error) {
	p := r.p
	p.Listed, p.ApprovedVersionID, p.Deleted = r.listed == 1, r.approved.String, r.deleted.Valid
	var err error
	if p.CreatedAt, err = parseTime("presets.created_at", r.created); err != nil {
		return preset.Preset{}, err
	}
	if p.UpdatedAt, err = parseTime("presets.updated_at", r.updated); err != nil {
		return preset.Preset{}, err
	}
	return p, nil
}

type versionRow struct {
	v                                       preset.Version
	sourceType, status, created             string
	repoURL, repoRef, reason, reviewer, rAt sql.NullString
}

func (r *versionRow) dest() []any {
	return []any{&r.v.ID, &r.v.PresetID, &r.sourceType, &r.repoURL, &r.repoRef, &r.v.FileName, &r.v.FileSize, &r.v.SHA256,
		&r.status, &r.reason, &r.reviewer, &r.rAt, &r.created}
}

func (r *versionRow) value() (preset.Version, error) {
	v := r.v
	v.SourceType, v.Status = preset.SourceType(r.sourceType), preset.Status(r.status)
	v.RepoURL, v.RepoRef, v.RejectReason, v.ReviewedBy = r.repoURL.String, r.repoRef.String, r.reason.String, r.reviewer.String
	var err error
	if v.CreatedAt, err = parseTime("preset_versions.created_at", r.created); err != nil {
		return preset.Version{}, err
	}
	if r.rAt.Valid {
		if v.ReviewedAt, err = parseTime("preset_versions.reviewed_at", r.rAt.String); err != nil {
			return preset.Version{}, err
		}
	}
	return v, nil
}

func scanPreset(row rowScanner) (preset.Preset, error) {
	var r presetRow
	err := row.Scan(r.dest()...)
	if errors.Is(err, sql.ErrNoRows) {
		return preset.Preset{}, preset.ErrNotFound
	}
	if err != nil {
		return preset.Preset{}, fmt.Errorf("select preset: %w", err)
	}
	return r.value()
}

func scanVersion(row rowScanner) (preset.Version, error) {
	var r versionRow
	err := row.Scan(r.dest()...)
	if errors.Is(err, sql.ErrNoRows) {
		return preset.Version{}, preset.ErrVersionNotFound
	}
	if err != nil {
		return preset.Version{}, fmt.Errorf("select preset version: %w", err)
	}
	return r.value()
}

func scanDetail(row rowScanner) (preset.Detail, error) {
	var pr presetRow
	var vr versionRow
	err := row.Scan(append(pr.dest(), vr.dest()...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return preset.Detail{}, preset.ErrNotFound
	}
	if err != nil {
		return preset.Detail{}, fmt.Errorf("select preset detail: %w", err)
	}
	p, err := pr.value()
	if err != nil {
		return preset.Detail{}, err
	}
	v, err := vr.value()
	if err != nil {
		return preset.Detail{}, err
	}
	return preset.Detail{Preset: p, Latest: v}, nil
}
