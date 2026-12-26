package store

import "context"

// Setting は key の値を返す。保存されていなければ ok は false。
func (s *Store) Setting(ctx context.Context, key string) (value string, ok bool, err error) {
	rows, err := s.db.Query(ctx, "SELECT value FROM setting WHERE key = ?", key)
	if err != nil || len(rows.Values) == 0 {
		return "", false, err
	}
	value, ok = rows.Values[0][0].(string)
	return value, ok, nil
}

// SetSetting は key の値を保存する。
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.Execute(ctx,
		"INSERT INTO setting (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
	return err
}
