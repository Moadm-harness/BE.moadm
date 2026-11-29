package usecase

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
)

// File is a stored preset zip ready to stream. The caller must close Content.
type File struct {
	Content  io.ReadSeekCloser
	ModTime  time.Time
	BaseName string
	SHA256   string
}

// PresetDownloadUsecase decides who may download the approved file of a preset.
type PresetDownloadUsecase struct {
	presets   PresetRepository
	purchases PurchaseRepository
	accounts  AccountRepository
	files     FileStore
}

// NewPresetDownloadUsecase returns a PresetDownloadUsecase.
func NewPresetDownloadUsecase(presets PresetRepository, purchases PurchaseRepository, accounts AccountRepository, files FileStore) *PresetDownloadUsecase {
	return &PresetDownloadUsecase{presets: presets, purchases: purchases, accounts: accounts, files: files}
}

// Download opens the approved file for a buyer with a paid purchase, the seller, or an operator, with no count or time limit.
// Others get ErrForbidden for a public preset and preset.ErrNotFound for a hidden one.
func (u *PresetDownloadUsecase) Download(ctx context.Context, accountID, presetID string) (File, error) {
	p, err := u.presets.FindByID(ctx, presetID)
	if err != nil {
		return File{}, fmt.Errorf("다운로드할 프리셋 조회 실패: %w", err)
	}
	allowed, err := u.allowed(ctx, accountID, p)
	if err != nil {
		return File{}, err
	}
	if !allowed {
		if p.Public() {
			return File{}, ErrForbidden
		}
		return File{}, preset.ErrNotFound
	}
	if p.ApprovedVersionID == "" {
		return File{}, preset.ErrNotFound
	}
	v, err := u.presets.FindVersionOf(ctx, p.ID, p.ApprovedVersionID)
	if err != nil {
		return File{}, fmt.Errorf("승인된 버전 조회 실패: %w", err)
	}
	return openFile(u.files, v, p.ID)
}

func (u *PresetDownloadUsecase) allowed(ctx context.Context, accountID string, p preset.Preset) (bool, error) {
	if p.SellerID == accountID {
		return true, nil
	}
	paid, err := u.purchases.HasPaid(ctx, accountID, p.ID)
	if err != nil {
		return false, fmt.Errorf("결제 완료 구매 확인 실패: %w", err)
	}
	if paid {
		return true, nil
	}
	admin, err := u.accounts.IsAdmin(ctx, accountID)
	if err != nil {
		return false, fmt.Errorf("운영자 확인 실패: %w", err)
	}
	return admin, nil
}

func openFile(files FileStore, v preset.Version, baseName string) (File, error) {
	content, modTime, err := files.Open(v.FileName)
	if err != nil {
		return File{}, fmt.Errorf("프리셋 파일 %s 열기 실패: %w", v.FileName, err)
	}
	return File{Content: content, ModTime: modTime, BaseName: baseName, SHA256: v.SHA256}, nil
}
