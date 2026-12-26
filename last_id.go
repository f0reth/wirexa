package main

import (
	"context"

	"github.com/f0reth/Wirexa/internal/infrastructure/store"
)

const (
	lastProfileKey = "mqtt.last_profile"
	lastRequestKey = "http.last_request"
)

// lastID は、最後に選んだものの ID を DB の key に保存する。
type lastID struct {
	store *store.Store
	key   string
}

// Load は保存した ID を返す。なければ空を返す。
func (l lastID) Load() (string, error) {
	id, _, err := l.store.Setting(context.Background(), l.key)
	return id, err
}

// Save は次の起動のために保存する。
func (l lastID) Save(id string) error {
	return l.store.SetSetting(context.Background(), l.key, id)
}
