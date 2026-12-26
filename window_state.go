package main

import (
	"context"
	"encoding/json"

	"github.com/egoist/mygo"

	"github.com/f0reth/Wirexa/internal/infrastructure/store"
)

const windowStatesKey = "windowStates"

// windowStates は、ウィンドウの位置と大きさを DB に保存する mygo.WindowStateStore。
type windowStates struct {
	store *store.Store
}

// LoadWindowStates は保存した状態を返す。エラーのとき MyGo は既定の大きさで開く。
func (w windowStates) LoadWindowStates() (map[string]mygo.WindowState, error) {
	value, ok, err := w.store.Setting(context.Background(), windowStatesKey)
	if err != nil || !ok {
		return nil, err
	}
	var states map[string]mygo.WindowState
	if err := json.Unmarshal([]byte(value), &states); err != nil {
		return nil, err
	}
	return states, nil
}

// SaveWindowStates は states で置き換える。
func (w windowStates) SaveWindowStates(states map[string]mygo.WindowState) error {
	value, err := json.Marshal(states)
	if err != nil {
		return err
	}
	return w.store.SetSetting(context.Background(), windowStatesKey, string(value))
}
