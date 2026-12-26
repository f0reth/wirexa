package store

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"

	"github.com/f0reth/Wirexa/internal/domain"
	mqttdomain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	udpdomain "github.com/f0reth/Wirexa/internal/domain/udp"
)

// Ordered は、利用者が並べ替えられる行の表。並び順は position 列に持つ。
type Ordered[T any] struct {
	db *sqlite.DB
	// fields は columns と同じ順で、item の項目へのポインターを返す。最初は ID。
	fields   func(item *T) []any
	table    string
	resource string // エラーに出す名前
	columns  []string
}

// UDPTargets は UDP の送信先の保存先を返す。
func (s *Store) UDPTargets() *Ordered[udpdomain.Target] {
	return &Ordered[udpdomain.Target]{
		db: s.db, table: "udp_target", resource: "target",
		columns: []string{"id", "name", "host", "port"},
		fields:  func(t *udpdomain.Target) []any { return []any{&t.ID, &t.Name, &t.Host, &t.Port} },
	}
}

// MQTTProfiles は MQTT の接続先の保存先を返す。
func (s *Store) MQTTProfiles() *Ordered[mqttdomain.Profile] {
	return &Ordered[mqttdomain.Profile]{
		db: s.db, table: "mqtt_profile", resource: "profile",
		columns: []string{"id", "name", "scheme", "host", "port", "client_id", "username", "password", "use_tls"},
		fields: func(p *mqttdomain.Profile) []any {
			return []any{&p.ID, &p.Name, &p.Scheme, &p.Host, &p.Port, &p.ClientID, &p.Username, &p.Password, &p.UseTLS}
		},
	}
}

// MQTTPresets は MQTT の発行の内容の保存先を返す。
func (s *Store) MQTTPresets() *Ordered[mqttdomain.Preset] {
	return &Ordered[mqttdomain.Preset]{
		db: s.db, table: "mqtt_preset", resource: "preset",
		columns: []string{"id", "name", "topic", "payload", "qos", "retain"},
		fields: func(p *mqttdomain.Preset) []any {
			return []any{&p.ID, &p.Name, &p.Topic, &p.Payload, &p.QoS, &p.Retain}
		},
	}
}

// List は並び順に返す。
func (o *Ordered[T]) List(ctx context.Context) ([]T, error) {
	rows, err := o.db.Query(ctx, "SELECT "+strings.Join(o.columns, ", ")+" FROM "+o.table+" ORDER BY position")
	if err != nil {
		return nil, err
	}
	items := make([]T, len(rows.Values))
	for i, row := range rows.Values {
		for column, field := range o.fields(&items[i]) {
			if !assign(field, row[column]) {
				return nil, fmt.Errorf("unexpected value in %s.%s: %T", o.table, o.columns[column], row[column])
			}
		}
	}
	return items, nil
}

// assign は DB の値を、ポインター field の先に入れる。型が合わなければ false を返す。
func assign(field, value any) bool {
	if text, ok := field.(*string); ok {
		*text, ok = value.(string)
		return ok
	}
	n, ok := value.(int64)
	switch f := field.(type) {
	case *int:
		*f = int(n)
	case *byte:
		*f = byte(n) //nolint:gosec // 保存する前に検証した QoS
	case *bool:
		*f = n != 0
	default:
		return false
	}
	return ok
}

// column はポインター field の先を、DB に渡す値にする。
func column(field any) any {
	switch f := field.(type) {
	case *string:
		return *f
	case *int:
		return *f
	case *byte:
		return int(*f)
	case *bool:
		if *f {
			return 1
		}
		return 0
	default:
		panic(fmt.Sprintf("store: unsupported column type %T", field))
	}
}

// values は item の項目を、columns と同じ順で返す。
func (o *Ordered[T]) values(item *T) []any {
	values := o.fields(item)
	for i, field := range values {
		values[i] = column(field)
	}
	return values
}

// Add は末尾に加える。
func (o *Ordered[T]) Add(ctx context.Context, item T) error {
	_, err := o.db.Execute(ctx, fmt.Sprintf("INSERT INTO %s (%s, position) SELECT %s, coalesce(max(position) + 1, 0) FROM %s",
		o.table, strings.Join(o.columns, ", "), strings.Join(slices.Repeat([]string{"?"}, len(o.columns)), ", "), o.table),
		o.values(&item)...)
	return err
}

// Update は並び順を変えずに書き換える。
func (o *Ordered[T]) Update(ctx context.Context, item T) error {
	values := o.values(&item)
	id := values[0]
	result, err := o.db.Execute(ctx, "UPDATE "+o.table+" SET "+strings.Join(o.columns[1:], " = ?, ")+" = ? WHERE id = ?",
		append(values[1:], id)...)
	return o.requireChange(result, err, fmt.Sprint(id))
}

// Delete は削除する。
func (o *Ordered[T]) Delete(ctx context.Context, id string) error {
	result, err := o.db.Execute(ctx, "DELETE FROM "+o.table+" WHERE id = ?", id)
	return o.requireChange(result, err, id)
}

func (o *Ordered[T]) requireChange(result sqlite.Result, err error, id string) error {
	if err == nil && result.Changes == 0 {
		return &domain.NotFoundError{Resource: o.resource, ID: id}
	}
	return err
}

// Move は id を beforeID の前へ動かす。beforeID が空なら末尾へ動かす。
func (o *Ordered[T]) Move(ctx context.Context, id, beforeID string) error {
	return o.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		rows, err := tx.Query("SELECT id FROM " + o.table + " ORDER BY position")
		if err != nil {
			return err
		}
		ids := make([]string, len(rows.Values))
		for i, row := range rows.Values {
			ids[i], _ = row[0].(string) //nolint:errcheck // STRICT の TEXT 列
		}
		ids, err = moveBefore(ids, id, beforeID, o.resource)
		if err != nil {
			return err
		}
		for position, id := range ids {
			if _, err := tx.Execute("UPDATE "+o.table+" SET position = ? WHERE id = ?", position, id); err != nil {
				return err
			}
		}
		return nil
	})
}
