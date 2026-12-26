package store

import (
	"slices"

	"github.com/f0reth/Wirexa/internal/domain"
)

// moveBefore は ids の中の id を beforeID の前へ動かした並びを返す。beforeID が空なら末尾へ動かす。
// 見つからない ID があれば、resource の NotFoundError を返す。
func moveBefore(ids []string, id, beforeID, resource string) ([]string, error) {
	from := slices.Index(ids, id)
	if from < 0 {
		return nil, &domain.NotFoundError{Resource: resource, ID: id}
	}
	if id == beforeID {
		return ids, nil
	}
	moved := slices.Delete(slices.Clone(ids), from, from+1)
	to := len(moved)
	if beforeID != "" {
		to = slices.Index(moved, beforeID)
		if to < 0 {
			return nil, &domain.NotFoundError{Resource: resource, ID: beforeID}
		}
	}
	return slices.Insert(moved, to, id), nil
}
