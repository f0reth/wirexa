package udpapp

import (
	"context"
	"uuid"

	domain "github.com/f0reth/Wirexa/internal/domain/udp"
)

// Targets は保存した送信先を扱う。変更する操作は、変更した後の一覧を返す。
type Targets struct {
	repo domain.TargetRepository
}

// NewTargets は Targets を生成する。
func NewTargets(repo domain.TargetRepository) *Targets { return &Targets{repo: repo} }

// List は送信先を、利用者が決めた順に返す。
func (t *Targets) List(ctx context.Context) ([]domain.Target, error) { return t.repo.List(ctx) }

// Save は target を保存する。ID が空なら、新しい送信先として末尾に加える。
func (t *Targets) Save(ctx context.Context, target domain.Target) ([]domain.Target, error) {
	if err := target.Validate(); err != nil {
		return nil, err
	}
	if target.ID == "" {
		target.ID = uuid.New().String()
		return t.listAfter(ctx, t.repo.Add(ctx, target))
	}
	return t.listAfter(ctx, t.repo.Update(ctx, target))
}

// Delete は送信先を削除する。
func (t *Targets) Delete(ctx context.Context, id string) ([]domain.Target, error) {
	return t.listAfter(ctx, t.repo.Delete(ctx, id))
}

// Move は id を beforeID の前へ動かす。beforeID が空なら末尾へ動かす。
func (t *Targets) Move(ctx context.Context, id, beforeID string) ([]domain.Target, error) {
	return t.listAfter(ctx, t.repo.Move(ctx, id, beforeID))
}

func (t *Targets) listAfter(ctx context.Context, err error) ([]domain.Target, error) {
	if err != nil {
		return nil, err
	}
	return t.repo.List(ctx)
}
