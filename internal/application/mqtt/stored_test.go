package mqttapp

import (
	"testing"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/infrastructure/store"
	"github.com/f0reth/Wirexa/internal/testutil"
)

func TestStored(t *testing.T) {
	st, _, err := store.Open(t.Context(), t.TempDir(), testutil.NoopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	profiles := NewProfiles(st.MQTTProfiles())
	if _, saveErr := profiles.Save(t.Context(), domain.Profile{Name: "ホストなし", Scheme: "mqtt", Port: 1883}); saveErr == nil {
		t.Error("誤ったプロファイルを保存できた")
	}
	saved, err := profiles.Save(t.Context(), domain.Profile{Name: "Local", Scheme: "mqtt", Host: "localhost", Port: 1883})
	if err != nil || len(saved) != 1 || saved[0].ID == "" || saved[0].Host != "localhost" {
		t.Errorf("profiles %+v %v", saved, err)
	}

	presets := NewPresets(st.MQTTPresets())
	if _, saveErr := presets.Save(t.Context(), domain.Preset{QoS: 3}); saveErr == nil {
		t.Error("QoS 3 を保存できた")
	}
	// 書きかけのトピックも保存できる。
	kept, err := presets.Save(t.Context(), domain.Preset{Name: "no name", Topic: "a/#"})
	if err != nil || len(kept) != 1 || kept[0].ID == "" || kept[0].Topic != "a/#" {
		t.Errorf("presets %+v %v", kept, err)
	}
}
