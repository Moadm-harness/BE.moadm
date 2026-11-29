package usecase

import (
	"context"
	"fmt"
	"io"

	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/platform/clock"
	"github.com/Moadm-harness/BE.moadm/internal/platform/token"
)

// KitUsecase saves, lists, reads, updates, and deletes an account's kits.
type KitUsecase struct {
	kits   KitRepository
	survey *survey.Survey
	clock  clock.Clock
	rand   io.Reader
}

// NewKitUsecase returns a KitUsecase that composes with s.
func NewKitUsecase(kits KitRepository, s *survey.Survey, c clock.Clock, rand io.Reader) *KitUsecase {
	return &KitUsecase{kits: kits, survey: s, clock: c, rand: rand}
}

// Create composes answers and saves the result as version 1.
func (u *KitUsecase) Create(ctx context.Context, accountID string, name kit.Name, answers survey.Answers) (kit.Kit, error) {
	composition, err := u.survey.Compose(answers)
	if err != nil {
		return kit.Kit{}, fmt.Errorf("답변 조합 실패: %w", err)
	}
	id, err := token.NewUUID(u.rand)
	if err != nil {
		return kit.Kit{}, fmt.Errorf("새 Kit ID 생성 실패: %w", err)
	}
	now := u.clock.Now()
	k := kit.Kit{
		ID:          id,
		AccountID:   accountID,
		Name:        name.String(),
		Answers:     u.survey.Normalize(answers),
		Composition: composition,
		Version:     1,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := u.kits.Insert(ctx, k, kit.MaxPerAccount); err != nil {
		return kit.Kit{}, fmt.Errorf("kit 저장 실패: %w", err)
	}
	return k, nil
}

// List returns the account's kits, newest first.
func (u *KitUsecase) List(ctx context.Context, accountID string) ([]kit.Summary, error) {
	items, err := u.kits.ListByAccount(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("kit 목록 조회 실패: %w", err)
	}
	return items, nil
}

// Get returns the saved snapshot of a kit the account owns.
func (u *KitUsecase) Get(ctx context.Context, accountID, kitID string) (kit.Kit, error) {
	k, err := u.kits.FindByIDAndAccount(ctx, kitID, accountID)
	if err != nil {
		return kit.Kit{}, fmt.Errorf("kit 조회 실패: %w", err)
	}
	return k, nil
}

// Update renames the kit, recomposes it from new answers, or both. A nil argument keeps the stored value.
func (u *KitUsecase) Update(ctx context.Context, accountID, kitID string, name *kit.Name, answers survey.Answers) (kit.Kit, error) {
	ch := kit.Changes{UpdatedAt: u.clock.Now()}
	if name != nil {
		s := name.String()
		ch.Name = &s
	}
	if answers != nil {
		composition, err := u.survey.Compose(answers)
		if err != nil {
			return kit.Kit{}, fmt.Errorf("답변 조합 실패: %w", err)
		}
		ch.Answers, ch.Composition = u.survey.Normalize(answers), &composition
	}
	k, err := u.kits.Update(ctx, kitID, accountID, ch)
	if err != nil {
		return kit.Kit{}, fmt.Errorf("kit 수정 실패: %w", err)
	}
	return k, nil
}

// Delete removes a kit the account owns.
func (u *KitUsecase) Delete(ctx context.Context, accountID, kitID string) error {
	if err := u.kits.Delete(ctx, kitID, accountID); err != nil {
		return fmt.Errorf("kit 삭제 실패: %w", err)
	}
	return nil
}
