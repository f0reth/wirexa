package mqttui

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

// topicsView は、ブローカーに流れているトピックを探して並べる。
func (x *session) topicsView() {
	ui.Row().Style(row).Children(func() {
		ui.Text(func() string { return fmt.Sprintf("Broker topics (%d)", len(x.topics.Get())) }).Style(heading, s.NoWrap(true))
		ui.Show(x.scanning, func() {
			ui.Button("Stop").Label("Stop scanning").OnClick(func() { x.stopScan() })
		}, func() {
			ui.Button("Scan").Label("Scan for topics").
				Disabled(func() bool { return x.state.Get() != domain.StateConnected }).OnClick(x.startScan)
		})
	})
	ui.List(x.topics, func(topic string) string { return topic }, func(topic string, _ ui.ListRow) { x.topicRow(topic) }).
		Label("Broker topics").
		Children(func() {
			ui.Text(func() string {
				if x.scanning.Get() {
					return "Scanning…"
				}
				return "No topics found"
			}).Style(muted)
		}).
		Style(s.Width(s.Fill), s.Grow(1))
}

func (x *session) topicRow(topic string) {
	subscribed := func() bool {
		return slices.ContainsFunc(x.subs.Get(), func(s subscription) bool { return s.Topic == topic })
	}
	ui.Row().Style(itemStyle).Children(func() {
		topicDot(topic)
		ui.Text(topic).Style(widgets.OneLine, monospace).TooltipTruncated()
		widgets.IconButton(widgets.IconPlus, "Subscribe to "+topic, func() { x.subscribe(topic, 0, func(bool) {}) }).
			Disabled(func() bool { return subscribed() || x.state.Get() != domain.StateConnected })
	})
}
