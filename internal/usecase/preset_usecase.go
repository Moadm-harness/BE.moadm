package usecase

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/hash"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
)

var errZipWithoutUpload = errors.New("zip source has no uploaded file")

// Source is a submitted preset file: an uploaded zip already staged, or a GitHub repository to download.
type Source struct {
	Type   preset.SourceType
	Upload preset.StagedFile
	Repo   preset.RepoSource
}

// NewPreset is a validated request to list a preset.
type NewPreset struct {
	Title       preset.Title
	Description preset.Description
	Price       preset.Price
	Source      Source
}

// ArchiveGate caps how many zip checks and GitHub downloads run at once.
type ArchiveGate struct {
	Limiter *hash.Limiter
	Wait    time.Duration
}

// PresetUsecase lists, changes, and reads presets, and takes in their files.
type PresetUsecase struct {
	presets  PresetRepository
	files    FileStore
	fetcher  RepoFetcher
	gate     ArchiveGate
	maxBytes int64
	clock    clock.Clock
	rand     io.Reader
}

// NewPresetUsecase returns a PresetUsecase that accepts files up to maxBytes.
func NewPresetUsecase(presets PresetRepository, files FileStore, fetcher RepoFetcher, gate ArchiveGate, maxBytes int64, c clock.Clock, rand io.Reader) *PresetUsecase {
	return &PresetUsecase{presets: presets, files: files, fetcher: fetcher, gate: gate, maxBytes: maxBytes, clock: c, rand: rand}
}

// StageUpload keeps an uploaded file in temporary storage. A file over the limit gives preset.ErrFileTooLarge.
func (u *PresetUsecase) StageUpload(ctx context.Context, r io.Reader) (preset.StagedFile, error) {
	return u.files.Stage(ctx, r, u.maxBytes)
}

// Create checks the file and saves a new preset whose first version waits for review.
// It owns in.Source.Upload from the call on: the file stays on success and is removed on failure.
func (u *PresetUsecase) Create(ctx context.Context, sellerID string, in NewPreset) (preset.Detail, error) {
	staged, err := u.ingest(ctx, in.Source)
	if err != nil {
		return preset.Detail{}, err
	}
	presetID, err := token.NewUUID(u.rand)
	if err != nil {
		staged.Discard()
		return preset.Detail{}, fmt.Errorf("새 프리셋 ID 생성 실패: %w", err)
	}
	now := u.clock.Now()
	v, err := u.newVersion(presetID, in.Source, staged, now)
	if err != nil {
		return preset.Detail{}, err
	}
	p := preset.Preset{
		ID:          presetID,
		SellerID:    sellerID,
		Title:       in.Title.String(),
		Description: in.Description.String(),
		PriceKrw:    in.Price.Krw(),
		Listed:      true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := u.presets.InsertWithVersion(ctx, p, v); err != nil {
		staged.Discard()
		return preset.Detail{}, fmt.Errorf("프리셋 저장 실패: %w", err)
	}
	return preset.Detail{Preset: p, Latest: v}, nil
}

// CheckSubmittable tells whether sellerID may submit a new version now, before the request body is read.
func (u *PresetUsecase) CheckSubmittable(ctx context.Context, sellerID, presetID string) error {
	p, err := u.presets.FindByID(ctx, presetID)
	if err != nil {
		return fmt.Errorf("버전 제출용 프리셋 조회 실패: %w", err)
	}
	switch {
	case p.Deleted:
		return preset.ErrNotFound
	case p.SellerID != sellerID:
		return preset.ErrNotOwner
	}
	pending, err := u.presets.HasPendingVersion(ctx, presetID)
	if err != nil {
		return fmt.Errorf("심사 대기 버전 확인 실패: %w", err)
	}
	if pending {
		return preset.ErrVersionPending
	}
	return nil
}

// SubmitVersion checks the file and adds it as a new pending version. It owns src.Upload like Create.
func (u *PresetUsecase) SubmitVersion(ctx context.Context, sellerID, presetID string, src Source) (preset.Detail, error) {
	staged, err := u.ingest(ctx, src)
	if err != nil {
		return preset.Detail{}, err
	}
	v, err := u.newVersion(presetID, src, staged, u.clock.Now())
	if err != nil {
		return preset.Detail{}, err
	}
	d, err := u.presets.InsertVersion(ctx, sellerID, v)
	if err != nil {
		staged.Discard()
		return preset.Detail{}, fmt.Errorf("프리셋 버전 저장 실패: %w", err)
	}
	return d, nil
}

// Update changes the listing fields at once, without a new review.
func (u *PresetUsecase) Update(ctx context.Context, sellerID, presetID string, ch preset.Changes) (preset.Detail, error) {
	ch.UpdatedAt = u.clock.Now()
	d, err := u.presets.Update(ctx, presetID, sellerID, ch)
	if err != nil {
		return preset.Detail{}, fmt.Errorf("프리셋 수정 실패: %w", err)
	}
	return d, nil
}

// Delete hides the preset. Buyers who paid keep their downloads.
func (u *PresetUsecase) Delete(ctx context.Context, sellerID, presetID string) error {
	if err := u.presets.SoftDelete(ctx, presetID, sellerID, u.clock.Now()); err != nil {
		return fmt.Errorf("프리셋 삭제 실패: %w", err)
	}
	return nil
}

// ListPublic returns a page of public presets and the cursor of the next page, if any.
func (u *PresetUsecase) ListPublic(ctx context.Context, page preset.Page) ([]preset.Preset, *preset.Cursor, error) {
	items, err := u.presets.ListPublic(ctx, peek(page))
	if err != nil {
		return nil, nil, fmt.Errorf("공개 프리셋 목록 조회 실패: %w", err)
	}
	items, next := pageOf(items, page.Limit, func(p preset.Preset) preset.Cursor { return preset.Cursor{CreatedAt: p.CreatedAt, ID: p.ID} })
	return items, next, nil
}

// GetPublic returns a public preset, otherwise preset.ErrNotFound.
func (u *PresetUsecase) GetPublic(ctx context.Context, presetID string) (preset.Preset, error) {
	p, err := u.presets.FindPublic(ctx, presetID)
	if err != nil {
		return preset.Preset{}, fmt.Errorf("공개 프리셋 조회 실패: %w", err)
	}
	return p, nil
}

// ListMine returns a page of the seller's presets with their newest versions.
func (u *PresetUsecase) ListMine(ctx context.Context, sellerID string, page preset.Page) ([]preset.Detail, *preset.Cursor, error) {
	items, err := u.presets.ListBySeller(ctx, sellerID, peek(page))
	if err != nil {
		return nil, nil, fmt.Errorf("내 프리셋 목록 조회 실패: %w", err)
	}
	items, next := pageOf(items, page.Limit, func(d preset.Detail) preset.Cursor { return preset.Cursor{CreatedAt: d.CreatedAt, ID: d.ID} })
	return items, next, nil
}

// Why: commit before the insert so the row never points to a missing file; a failed insert removes the file.
func (u *PresetUsecase) newVersion(presetID string, src Source, staged preset.StagedFile, now time.Time) (preset.Version, error) {
	versionID, err := token.NewUUID(u.rand)
	if err != nil {
		staged.Discard()
		return preset.Version{}, fmt.Errorf("새 버전 ID 생성 실패: %w", err)
	}
	v := preset.Version{
		ID:         versionID,
		PresetID:   presetID,
		SourceType: src.Type,
		FileName:   preset.FileNameFor(versionID),
		FileSize:   staged.Size(),
		SHA256:     staged.SHA256(),
		Status:     preset.StatusPending,
		CreatedAt:  now,
	}
	if src.Type == preset.SourceGit {
		v.RepoURL, v.RepoRef = src.Repo.URL(), src.Repo.Ref
	}
	if err := staged.Commit(v.FileName); err != nil {
		staged.Discard()
		return preset.Version{}, fmt.Errorf("프리셋 파일 확정 실패: %w", err)
	}
	return v, nil
}

func (u *PresetUsecase) ingest(ctx context.Context, src Source) (preset.StagedFile, error) {
	switch src.Type {
	case preset.SourceZip:
		if src.Upload == nil {
			return nil, errZipWithoutUpload
		}
		if err := u.checkUpload(ctx, src.Upload); err != nil {
			src.Upload.Discard()
			return nil, err
		}
		return src.Upload, nil
	case preset.SourceGit:
		return u.fetchRepo(ctx, src.Repo)
	}
	return nil, preset.ErrUnsupportedSourceType
}

// Why: the slot is taken after the upload is staged, so a slow client cannot hold it while it sends the body.
func (u *PresetUsecase) checkUpload(ctx context.Context, f preset.StagedFile) error {
	release, err := u.enter(ctx)
	if err != nil {
		return err
	}
	defer release()
	return preset.ValidateArchive(f.ReaderAt(), f.Size())
}

func (u *PresetUsecase) fetchRepo(ctx context.Context, src preset.RepoSource) (preset.StagedFile, error) {
	release, err := u.enter(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	body, err := u.fetcher.Fetch(ctx, src)
	if err != nil {
		return nil, fmt.Errorf("저장소 내려받기 실패: %w", err)
	}
	staged, err := u.files.Stage(ctx, body, u.maxBytes)
	_ = body.Close()
	if err != nil {
		return nil, fmt.Errorf("저장소 압축 파일 임시 저장 실패: %w", err)
	}
	if err := preset.ValidateArchive(staged.ReaderAt(), staged.Size()); err != nil {
		staged.Discard()
		return nil, err
	}
	return staged, nil
}

func (u *PresetUsecase) enter(ctx context.Context) (func(), error) {
	waitCtx, cancel := context.WithTimeout(ctx, u.gate.Wait)
	defer cancel()
	if err := u.gate.Limiter.Acquire(waitCtx); err != nil {
		return nil, waitError(fmt.Errorf("압축 검사 슬롯 대기 실패: %w", err))
	}
	return u.gate.Limiter.Release, nil
}

func peek(p preset.Page) preset.Page {
	return preset.Page{After: p.After, Limit: p.Limit + 1}
}

// Why: lists ask for one item more than the page, and that extra item tells whether a next page exists.
func pageOf[T any](items []T, limit int, key func(T) preset.Cursor) ([]T, *preset.Cursor) {
	if len(items) <= limit {
		return items, nil
	}
	items = items[:limit]
	next := key(items[limit-1])
	return items, &next
}
