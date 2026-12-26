package store

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/plugins/sqlite"

	"github.com/f0reth/Wirexa/internal/domain"
	udpdomain "github.com/f0reth/Wirexa/internal/domain/udp"
)

const targetResource = "target"

var _ udpdomain.TargetRepository = (*UDPTargets)(nil)

// UDPTargets は UDP の送信先を保存する。
type UDPTargets struct {
	db *sqlite.DB
}

// UDPTargets は UDP の送信先の保存先を返す。
func (s *Store) UDPTargets() *UDPTargets { return &UDPTargets{db: s.db} }

// List は送信先を並び順に返す。
func (t *UDPTargets) List(ctx context.Context) ([]udpdomain.Target, error) {
	rows, err := t.db.Query(ctx, "SELECT id, name, host, port FROM udp_target ORDER BY position")
	if err != nil {
		return nil, err
	}
	targets := make([]udpdomain.Target, 0, len(rows.Values))
	for _, row := range rows.Values {
		id, idOK := row[0].(string)
		name, nameOK := row[1].(string)
		host, hostOK := row[2].(string)
		port, portOK := row[3].(int64)
		if !idOK || !nameOK || !hostOK || !portOK {
			return nil, fmt.Errorf("unexpected udp_target row: %v", row)
		}
		targets = append(targets, udpdomain.Target{ID: id, Name: name, Host: host, Port: int(port)})
	}
	return targets, nil
}

// Add は末尾に加える。
func (t *UDPTargets) Add(ctx context.Context, target udpdomain.Target) error {
	_, err := t.db.Execute(ctx, `INSERT INTO udp_target (id, position, name, host, port)
		SELECT ?, coalesce(max(position) + 1, 0), ?, ?, ? FROM udp_target`,
		target.ID, target.Name, target.Host, target.Port)
	return err
}

// Update は並び順を変えずに書き換える。
func (t *UDPTargets) Update(ctx context.Context, target udpdomain.Target) error {
	result, err := t.db.Execute(ctx, "UPDATE udp_target SET name = ?, host = ?, port = ? WHERE id = ?",
		target.Name, target.Host, target.Port, target.ID)
	return requireChange(result, err, target.ID)
}

// Delete は削除する。
func (t *UDPTargets) Delete(ctx context.Context, id string) error {
	result, err := t.db.Execute(ctx, "DELETE FROM udp_target WHERE id = ?", id)
	return requireChange(result, err, id)
}

func requireChange(result sqlite.Result, err error, id string) error {
	if err == nil && result.Changes == 0 {
		return &domain.NotFoundError{Resource: targetResource, ID: id}
	}
	return err
}

// Move は id を beforeID の前へ動かす。beforeID が空なら末尾へ動かす。
func (t *UDPTargets) Move(ctx context.Context, id, beforeID string) error {
	return t.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		rows, err := tx.Query("SELECT id FROM udp_target ORDER BY position")
		if err != nil {
			return err
		}
		ids := make([]string, len(rows.Values))
		for i, row := range rows.Values {
			ids[i], _ = row[0].(string) //nolint:errcheck // STRICT の TEXT 列
		}
		ids, err = moveBefore(ids, id, beforeID, targetResource)
		if err != nil {
			return err
		}
		for position, id := range ids {
			if _, err := tx.Execute("UPDATE udp_target SET position = ? WHERE id = ?", position, id); err != nil {
				return err
			}
		}
		return nil
	})
}
