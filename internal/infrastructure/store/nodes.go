package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/egoist/mygo/plugins/sqlite"

	"github.com/f0reth/Wirexa/internal/domain"
	httpdomain "github.com/f0reth/Wirexa/internal/domain/http"
)

var (
	errInsideRequest = errors.New("a request cannot contain other items")
	errInsideItself  = errors.New("a folder cannot be moved into itself")
)

// Nodes は HTTP のフォルダーとリクエストの保存先。
type Nodes struct{ db *sqlite.DB }

var _ httpdomain.NodeRepository = (*Nodes)(nil)

// HTTPNodes は HTTP のフォルダーとリクエストの保存先を返す。
func (s *Store) HTTPNodes() *Nodes { return &Nodes{s.db} }

// List は、同じ親の中では並び順に返す。
func (n *Nodes) List(ctx context.Context) ([]httpdomain.Node, error) {
	rows, err := n.db.Query(ctx, `SELECT id, coalesce(parent_id, ''), name, coalesce(json_extract(request, '$.method'), ''),
		request IS NULL, expanded FROM node ORDER BY position`)
	if err != nil {
		return nil, err
	}
	nodes := make([]httpdomain.Node, len(rows.Values))
	for i, row := range rows.Values {
		v := &nodes[i]
		for column, field := range []any{&v.ID, &v.ParentID, &v.Name, &v.Method, &v.Folder, &v.Expanded} {
			if !assign(field, row[column]) {
				return nil, fmt.Errorf("unexpected value in column %d of node: %T", column, row[column])
			}
		}
	}
	return nodes, nil
}

// Add は親の末尾に加える。req が nil ならフォルダーにする。
func (n *Nodes) Add(ctx context.Context, id, parentID, name string, req *httpdomain.Request) error {
	var request any
	if req != nil {
		text, err := encodeRequest(req)
		if err != nil {
			return err
		}
		request = text
	}
	return n.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if err := checkParent(tx, id, parentID); err != nil {
			return err
		}
		_, err := tx.Execute(`INSERT INTO node (id, parent_id, position, name, request)
			SELECT ?, nullif(?, ''), coalesce(max(position) + 1, 0), ?, ? FROM node`,
			id, parentID, name, request)
		return err
	})
}

// Rename は名前を変える。
func (n *Nodes) Rename(ctx context.Context, id, name string) error {
	return n.update(ctx, id, "UPDATE node SET name = ? WHERE id = ?", name, id)
}

// SetExpanded は開閉を書き換える。
func (n *Nodes) SetExpanded(ctx context.Context, id string, expanded bool) error {
	return n.update(ctx, id, "UPDATE node SET expanded = ? WHERE id = ?", column(&expanded), id)
}

// Delete は中にあるものも消す。
func (n *Nodes) Delete(ctx context.Context, id string) error {
	return n.update(ctx, id, "DELETE FROM node WHERE id = ?", id)
}

// UpdateRequest はリクエストの中身を書き換える。
func (n *Nodes) UpdateRequest(ctx context.Context, id string, req *httpdomain.Request) error {
	text, err := encodeRequest(req)
	if err != nil {
		return err
	}
	return n.update(ctx, id, "UPDATE node SET request = ? WHERE id = ? AND request IS NOT NULL", text, id)
}

func (n *Nodes) update(ctx context.Context, id, statement string, args ...any) error {
	result, err := n.db.Execute(ctx, statement, args...)
	if err == nil && result.Changes == 0 {
		return notFound(id)
	}
	return err
}

// Request はリクエストの中身を返す。
func (n *Nodes) Request(ctx context.Context, id string) (httpdomain.Request, error) {
	rows, err := n.db.Query(ctx, "SELECT request FROM node WHERE id = ? AND request IS NOT NULL", id)
	if err != nil {
		return httpdomain.Request{}, err
	}
	if len(rows.Values) == 0 {
		return httpdomain.Request{}, notFound(id)
	}
	text, _ := rows.Values[0][0].(string) //nolint:errcheck // STRICT の TEXT 列
	return decodeRequest(text)
}

// Move は parentID の中の、beforeID の前へ動かす。beforeID が空なら末尾へ動かす。
func (n *Nodes) Move(ctx context.Context, id, parentID, beforeID string) error {
	return n.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if err := checkParent(tx, id, parentID); err != nil {
			return err
		}
		result, err := tx.Execute("UPDATE node SET parent_id = nullif(?, '') WHERE id = ?", parentID, id)
		if err != nil {
			return err
		}
		if result.Changes == 0 {
			return notFound(id)
		}
		ids, err := stringsOf(tx, "SELECT id FROM node WHERE parent_id IS nullif(?, '') ORDER BY position", parentID)
		if err != nil {
			return err
		}
		if ids, err = moveBefore(ids, id, beforeID, "item"); err != nil {
			return err
		}
		return renumber(tx, "node", ids)
	})
}

// checkParent は、id を parentID の中に入れてよいかを確かめる。
func checkParent(tx *sqlite.Tx, id, parentID string) error {
	if parentID == "" {
		return nil
	}
	rows, err := tx.Query("SELECT request IS NULL FROM node WHERE id = ?", parentID)
	if err != nil {
		return err
	}
	if len(rows.Values) == 0 {
		return notFound(parentID)
	}
	if rows.Values[0][0] != int64(1) {
		return errInsideRequest
	}
	rows, err = tx.Query(`WITH RECURSIVE up(id) AS (
		SELECT ?1 UNION SELECT parent_id FROM node JOIN up USING (id) WHERE parent_id IS NOT NULL
	) SELECT 1 FROM up WHERE id = ?2`, parentID, id)
	if err == nil && len(rows.Values) > 0 {
		return errInsideItself
	}
	return err
}

func notFound(id string) error { return &domain.NotFoundError{Resource: "item", ID: id} }
