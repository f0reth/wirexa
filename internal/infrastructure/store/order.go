package store

import (
	"slices"

	"github.com/egoist/mygo/plugins/sqlite"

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

// stringsOf は、TEXT の列を 1 つだけ返す問い合わせの結果を返す。
func stringsOf(tx *sqlite.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rows.Values))
	for i, row := range rows.Values {
		out[i], _ = row[0].(string) //nolint:errcheck // STRICT の TEXT 列
	}
	return out, nil
}

// renumber は、ids の行の position を並びのとおりに振り直す。
func renumber(tx *sqlite.Tx, table string, ids []string) error {
	for position, id := range ids {
		if _, err := tx.Execute("UPDATE "+table+" SET position = ? WHERE id = ?", position, id); err != nil {
			return err
		}
	}
	return nil
}
