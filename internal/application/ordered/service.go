// Package ordered は、利用者が決めた順に並ぶものを保存するサービスを提供する。
package ordered

import (
	"context"
	"uuid"

	"github.com/f0reth/Wirexa/internal/domain"
)

// Service は並び順を持つものを扱う。変更する操作は、変更した後の一覧を返す。
type Service[T any] struct {
	repo     domain.OrderedRepository[T]
	id       func(item *T) *string
	validate func(item *T) error
}

// New は Service を生成する。id は ID の項目を返し、validate は保存してよい内容かを確かめる。
func New[T any](repo domain.OrderedRepository[T], id func(item *T) *string, validate func(item *T) error) *Service[T] {
	return &Service[T]{repo: repo, id: id, validate: validate}
}

// List は一覧を、利用者が決めた順に返す。
func (s *Service[T]) List(ctx context.Context) ([]T, error) { return s.repo.List(ctx) }

// Save は item を保存する。ID が空なら、新しいものとして末尾に加える。
func (s *Service[T]) Save(ctx context.Context, item T) ([]T, error) {
	if err := s.validate(&item); err != nil {
		return nil, err
	}
	if id := s.id(&item); *id == "" {
		*id = uuid.New().String()
		return s.listAfter(ctx, s.repo.Add(ctx, item))
	}
	return s.listAfter(ctx, s.repo.Update(ctx, item))
}

// Delete は削除する。
func (s *Service[T]) Delete(ctx context.Context, id string) ([]T, error) {
	return s.listAfter(ctx, s.repo.Delete(ctx, id))
}

// Move は id を beforeID の前へ動かす。beforeID が空なら末尾へ動かす。
func (s *Service[T]) Move(ctx context.Context, id, beforeID string) ([]T, error) {
	return s.listAfter(ctx, s.repo.Move(ctx, id, beforeID))
}

func (s *Service[T]) listAfter(ctx context.Context, err error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	return s.repo.List(ctx)
}
