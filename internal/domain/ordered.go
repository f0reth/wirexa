package domain

import "context"

// OrderedRepository は、利用者が決めた順に並ぶものを保存する。
// Update、Delete、Move は、ID が見つからなければ NotFoundError を返す。
type OrderedRepository[T any] interface {
	List(ctx context.Context) ([]T, error)
	// Add は末尾に加える。
	Add(ctx context.Context, item T) error
	// Update は並び順を変えずに書き換える。
	Update(ctx context.Context, item T) error
	Delete(ctx context.Context, id string) error
	// Move は id を beforeID の前へ動かす。beforeID が空なら末尾へ動かす。
	Move(ctx context.Context, id, beforeID string) error
}
