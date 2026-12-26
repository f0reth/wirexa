package mqttui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/uitest"
)

// fakePresets はプリセットをメモリに持ち、保存した回数を数える。
type fakePresets struct {
	err   error
	items []domain.Preset
	saves int
}

func (f *fakePresets) List(context.Context) ([]domain.Preset, error) {
	return slices.Clone(f.items), f.err
}

func (f *fakePresets) Save(ctx context.Context, p domain.Preset) ([]domain.Preset, error) {
	f.saves++
	if f.err != nil {
		return nil, f.err
	}
	if i := slices.IndexFunc(f.items, func(o domain.Preset) bool { return o.ID == p.ID }); i >= 0 {
		f.items[i] = p
	} else {
		p.ID = fmt.Sprint("p", len(f.items))
		f.items = append(f.items, p)
	}
	return f.List(ctx)
}

func (f *fakePresets) Delete(ctx context.Context, id string) ([]domain.Preset, error) {
	f.items = slices.DeleteFunc(f.items, func(o domain.Preset) bool { return o.ID == id })
	return f.List(ctx)
}

func (f *fakePresets) Move(ctx context.Context, _, _ string) ([]domain.Preset, error) {
	return f.List(ctx)
}

func (x *screenTest) wantPresets(want ...domain.Preset) {
	x.T.Helper()
	x.Settle()
	if !slices.Equal(x.presets.items, want) {
		x.T.Errorf("保存 %+v\nwant %+v", x.presets.items, want)
	}
}

func TestPublish(t *testing.T) {
	connected(t, func(x *screenTest) {
		x.Click("Publish")
		x.Fill("Publish topic", "devices/lamp")
		x.Choose("Publish QoS", "QoS 1")
		x.Click("Retain")
		x.Fill("Payload", "on")
		x.Click("Publish message")
		x.wantCalls("publish conn1 devices/lamp on 1 true")
		x.Want("Published to devices/lamp at")

		x.conns.err = errors.New("must not contain wildcards")
		x.Fill("Publish topic", "a/#")
		x.Key(0, ui.KeyEnter)
		x.wantCalls("publish conn1 a/# on 1 true")
		x.Want("Failed to publish", "must not contain wildcards")
		x.WantNot("Published to")
		x.WantValue("Payload", "on")
		x.conns.err = nil

		x.status(domain.StateReconnecting, nil)
		x.wantDisabled("Publish message", true)
		x.Click("Publish topic")
		x.Key(0, ui.KeyEnter)
		x.wantCalls()

		x.Click("Beta") // フォームはブローカーを切り替えても残る。
		x.WantValue("Publish topic", "a/#")
		x.wantPresets() // プリセットを選んでいなければ保存しない。
		x.Click("Subscribe")
		x.Want("No subscriptions")
	})
}

func TestPresets(t *testing.T) {
	connected(t, func(x *screenTest) {
		x.Click("Publish")
		x.Want("No presets yet")
		x.Fill("Publish topic", "draft")
		x.Click("New Preset")
		x.Want("no name")
		x.WantValue("Publish topic", "") // 新しいプリセットは空なので、フォームも空になる。
		x.Fill("Preset name", "Lamp")
		x.Fill("Publish topic", "lamp")
		x.Fill("Payload", "on\noff")
		x.Choose("Publish QoS", "QoS 2")
		x.Click("Retain")
		lamp := domain.Preset{ID: "p0", Name: "Lamp", Topic: "lamp", Payload: "on\noff", QoS: 2, Retain: true}
		x.wantPresets(lamp)
		x.Click("New Preset")
		x.Fill("Publish topic", "fan")
		fan := domain.Preset{ID: "p1", Topic: "fan"}
		x.wantPresets(lamp, fan)

		saves := x.presets.saves
		x.Click("Lamp")
		x.WantValue("Payload", "on\noff")
		x.WantValue("Publish QoS", "QoS 2")
		if !x.Access("Retain").Checked {
			t.Error("Retain が読み込まれない")
		}
		x.Click("Beta") // 画面を作り直しても、選んだものと内容は変わらない。
		x.WantValue("Preset name", "Lamp")
		x.Settle()
		if x.presets.saves != saves {
			t.Error("読み込んだだけで保存した")
		}

		x.Click("Delete preset Lamp")
		x.Click("Delete")
		x.WantDialog("Cancel", false)
		x.WantValue("Payload", "on\noff") // 消しても、書いた内容はフォームに残る。
		x.Fill("Publish topic", "changed")
		x.wantPresets(fan) // ほかのプリセットには保存しない。
		if x.Has("Preset name") {
			t.Error("選んでいないのに名前の欄がある")
		}
	})
}

// 書いた内容は、保存できなくても、画面を作り直しても失われない。選択を外して書いたものは、選び直しても混ざらない。
func TestPresets_KeepsWhatWasTyped(t *testing.T) {
	connected(t, func(x *screenTest) {
		x.Click("Publish")
		x.Click("New Preset")
		x.Fill("Publish topic", "saved")
		x.presets.err = errors.New("disk is full")
		x.Fill("Publish topic", "typed")
		x.Want("Failed to save preset", "disk is full")
		x.Click("Beta")
		x.WantValue("Publish topic", "typed")
		x.presets.err = nil

		x.sc.publish.presets.Selected.Set("")
		x.Settle()
		x.Fill("Publish topic", "other")
		x.Click("no name")
		x.WantValue("Publish topic", "saved")
		x.wantPresets(domain.Preset{ID: "p0", Topic: "saved"})
	})
}

func TestPublish_FitsSmallestWindow(t *testing.T) {
	connected(t, func(x *screenTest) {
		x.Resize(uitest.SmallestWidth, uitest.SmallestHeight)
		x.Settle()
		x.Click("Publish")
		x.Click("New Preset")
		x.Fill("Publish topic", "a")
		for _, name := range []string{"Preset name", "Payload", "Retain", "Publish message", "Delete preset no name"} {
			x.Click(name)
		}
	})
}
