package usecase

import (
	"context"
	"fmt"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
)

// PresetReviewUsecase lets operators list, read, approve, and reject submitted versions.
type PresetReviewUsecase struct {
	presets PresetRepository
	files   FileStore
	clock   clock.Clock
}

// NewPresetReviewUsecase returns a PresetReviewUsecase.
func NewPresetReviewUsecase(presets PresetRepository, files FileStore, c clock.Clock) *PresetReviewUsecase {
	return &PresetReviewUsecase{presets: presets, files: files, clock: c}
}

// List returns a page of versions with status, newest first. Versions of deleted presets are left out.
func (u *PresetReviewUsecase) List(ctx context.Context, status preset.Status, page preset.Page) ([]preset.Version, *preset.Cursor, error) {
	items, err := u.presets.ListVersions(ctx, status, peek(page))
	if err != nil {
		return nil, nil, fmt.Errorf("심사 버전 목록 조회 실패: %w", err)
	}
	items, next := pageOf(items, page.Limit, func(v preset.Version) preset.Cursor { return preset.Cursor{CreatedAt: v.CreatedAt, ID: v.ID} })
	return items, next, nil
}

// Approve makes a pending version the approved version of its preset.
func (u *PresetReviewUsecase) Approve(ctx context.Context, reviewerID, versionID string) (preset.Version, error) {
	v, err := u.presets.ApproveVersion(ctx, versionID, reviewerID, u.clock.Now())
	if err != nil {
		return preset.Version{}, fmt.Errorf("버전 승인 실패: %w", err)
	}
	return v, nil
}

// Reject rejects a pending version and keeps the reason for the seller.
func (u *PresetReviewUsecase) Reject(ctx context.Context, reviewerID, versionID string, reason preset.RejectReason) (preset.Version, error) {
	v, err := u.presets.RejectVersion(ctx, versionID, reviewerID, reason.String(), u.clock.Now())
	if err != nil {
		return preset.Version{}, fmt.Errorf("버전 반려 실패: %w", err)
	}
	return v, nil
}

// File opens the file of any version of a preset that is not deleted, for review.
func (u *PresetReviewUsecase) File(ctx context.Context, versionID string) (File, error) {
	v, err := u.presets.FindReviewVersion(ctx, versionID)
	if err != nil {
		return File{}, fmt.Errorf("심사용 버전 조회 실패: %w", err)
	}
	return openFile(u.files, v, v.ID)
}
