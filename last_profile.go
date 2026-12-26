package main

import (
	"context"

	"github.com/f0reth/Wirexa/internal/infrastructure/store"
)

const lastProfileKey = "mqtt.last_profile"

// lastProfile は最後に選んだ MQTT のプロファイルを DB に保存する mqttui.LastProfile。
type lastProfile struct {
	store *store.Store
}

// Load は保存した ID を返す。なければ空を返す。
func (l lastProfile) Load() (string, error) {
	id, _, err := l.store.Setting(context.Background(), lastProfileKey)
	return id, err
}

// Save は次の起動のために保存する。
func (l lastProfile) Save(id string) error {
	return l.store.SetSetting(context.Background(), lastProfileKey, id)
}
