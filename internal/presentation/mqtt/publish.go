package mqttui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/saved"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

// publishForm は発行のフォームと、保存したプリセットの一覧。どのブローカーでも同じものを使う。
// プリセットを選んでいる間は、フォームの変更をそのプリセットに保存する。
type publishForm struct {
	screen                    *Screen
	presets                   *saved.List[domain.Preset]
	name, topic, payload, qos *ui.Signal[string]
	retain                    *ui.Signal[bool]
	result                    *ui.Signal[string]
	// stored は選んでいるプリセットの、最後に読み込んだか保存した内容。
	stored domain.Preset
}

func newPublishForm(sc *Screen, presets saved.Store[domain.Preset], saver async.Runner) *publishForm {
	return &publishForm{
		screen: sc,
		name:   ui.NewSignal(""), topic: ui.NewSignal(""), payload: ui.NewSignal(""), qos: ui.NewSignal("0"),
		retain: ui.NewSignal(false), result: ui.NewSignal(""),
		presets: saved.New(saved.Kind[domain.Preset]{
			Noun: "preset",
			ID:   func(p domain.Preset) string { return p.ID },
			Title: func(p domain.Preset) string {
				if strings.TrimSpace(p.Name) == "" {
					return "no name"
				}
				return p.Name
			},
			Detail: func(p domain.Preset) string { return p.Topic },
		}, presets, saver),
	}
}

// preset は、今のフォームの内容を選んでいるプリセットのものとして返す。
func (f *publishForm) preset() domain.Preset {
	return domain.Preset{
		ID: f.presets.Selected.Get(), Name: f.name.Get(), Topic: f.topic.Get(), Payload: f.payload.Get(),
		QoS: qosOf(f.qos.Get()), Retain: f.retain.Get(),
	}
}

// load は p をフォームに入れる。
func (f *publishForm) load(p domain.Preset) {
	f.stored = p
	f.name.Set(p.Name)
	f.topic.Set(p.Topic)
	f.payload.Set(p.Payload)
	f.qos.Set(strconv.Itoa(int(p.QoS)))
	f.retain.Set(p.Retain)
}

func (f *publishForm) view(x *session) {
	ui.SplitPercent(f.screen.subsWidth,
		func() { ui.Column().Style(panel).Children(f.presetsView) },
		func() { ui.Column().Style(panel).Children(func() { f.formView(x) }) },
	).Reset(defaultSubsWidth).Limits(paneLimits).Label("Resize the presets").Style(s.Width(s.Fill), s.Height(s.Fill))
}

func (f *publishForm) presetsView() {
	widgets.SidebarHeader("Presets", func() {
		widgets.IconButton(widgets.IconPlus, "New Preset", func() {
			f.presets.Save(domain.Preset{}, func(p domain.Preset, err error) {
				if err == nil {
					f.presets.Selected.Set(p.ID)
				}
			})
		})
	})
	f.presets.View()
	ui.Watch(f.presets.Selected.Get, func(id, _ string) {
		// 画面を作り直しただけなら読み直さない。保存を待っている入力が、古い内容に戻ってしまう。
		if p, ok := f.presets.Find(id); ok && id != f.stored.ID {
			f.load(p)
		} else if id == "" {
			f.stored = domain.Preset{}
		}
	})
	ui.Watch(f.preset, func(p, _ domain.Preset) {
		if p.ID == "" || p.ID != f.stored.ID || p == f.stored {
			return
		}
		f.stored = p
		f.presets.Save(p, func(domain.Preset, error) {})
	})
}

func (f *publishForm) formView(x *session) {
	publish := func() { f.publish(x) }
	ui.Show(func() bool { return f.presets.Selected.Get() != "" }, func() {
		ui.TextInput(f.name).Placeholder("no name").Label("Preset name").Style(s.Width(s.Fill))
	})
	ui.Row().Style(row).Children(func() {
		ui.TextInput(f.topic).Placeholder("Topic").OnSubmit(publish).Label("Publish topic").Style(s.Grow(1), s.MinWidth(120))
		qosSelect(f.qos).Label("Publish QoS")
		ui.Checkbox(f.retain, "Retain")
	})
	ui.TextArea(f.payload).Placeholder("Message payload").OnSubmit(publish).Label("Payload").
		Style(s.Width(s.Fill), s.Grow(1), s.Font("monospace"))
	ui.Row().Style(row).Children(func() {
		ui.PrimaryButton("Publish").Label("Publish message").
			Disabled(func() bool { return x.state.Get() != domain.StateConnected }).OnClick(publish)
		ui.Text(f.result).Style(widgets.OneLine, muted)
	})
}

// publish はフォームの内容を送る。続けて押せるよう、応答を待つ間もボタンは使える。
func (f *publishForm) publish(x *session) {
	if x.state.Peek() != domain.StateConnected {
		return // Enter でも呼ばれるので、ボタンの無効化だけでは防げない。
	}
	id, p := x.connID, f.preset()
	f.result.Set("")
	x.do(func() error { return x.screen.conns.Publish(id, p.Topic, p.Payload, p.QoS, p.Retain) }, func(err error) {
		if err != nil {
			x.fail("Failed to publish", err)
			return
		}
		f.result.Set(fmt.Sprintf("Published to %s at %s", p.Topic, time.Now().Format(widgets.TimeFormat)))
	})
}
