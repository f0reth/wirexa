package mqttui

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

var (
	panel     = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8), s.Padding(8))
	heading   = s.Of(s.FontWeight(s.Bold), s.Grow(1))
	monospace = s.Of(s.Font("monospace"), s.FontSize(13))
	itemStyle = s.Of(s.Width(s.Fill), s.Gap(8), s.Padding(4, 6), s.Align(s.Center))
)

// paneLimits は左右の欄の最小の幅。
var paneLimits = ui.SplitLimits{FirstMin: 200, SecondMin: 240}

// qosSelect は QoS を選ばせる。値は "0" から "2"。
func qosSelect(qos *ui.Signal[string]) ui.Element {
	return ui.SelectNamed(qos, []string{"0", "1", "2"}, func(v string) string { return "QoS " + v }).Label("QoS").Style(s.Width(100))
}

func qosOf(value string) byte { return value[0] - '0' }

// subscribeView は購読の一覧と、受信したメッセージを並べる。
func (sc *Screen) subscribeView(x *session) {
	ui.SplitPercent(sc.subsWidth,
		func() {
			ui.SplitVerticalPercent(sc.topicsHeight,
				func() { ui.Column().Style(panel).Children(x.subscriptionsView) },
				func() { ui.Column().Style(panel).Children(x.topicsView) },
			).Second().Reset(defaultTopicsHeight).Limits(ui.SplitLimits{FirstMin: 180, SecondMin: 100}).
				Label("Resize the broker topics").Style(s.Width(s.Fill), s.Height(s.Fill))
		},
		func() {
			ui.SplitVertical(sc.detailHeight,
				func() { ui.Column().Style(panel).Children(x.messagesView) },
				func() { ui.Column().Style(panel).Children(x.detailView) },
			).Second().Reset(defaultDetailHeight).Label("Resize the message details").Style(s.Width(s.Fill), s.Height(s.Fill))
		},
	).Reset(defaultSubsWidth).Limits(paneLimits).Label("Resize the subscriptions").Style(s.Width(s.Fill), s.Height(s.Fill))
}

func (x *session) subscriptionsView() {
	connected := func() bool { return x.state.Get() == domain.StateConnected }
	ui.Text("Subscriptions").Style(s.FontWeight(s.Bold))
	ui.TextInput(x.topic).Placeholder("sensors/#").OnSubmit(x.addSubscription).Label("Topic").Style(s.Width(s.Fill))
	ui.Row().Style(row).Children(func() {
		qosSelect(x.qos)
		ui.PrimaryButton("Subscribe").Label("Subscribe to the topic").Disabled(func() bool { return !connected() }).OnClick(x.addSubscription).Style(s.Grow(1))
	})
	ui.List(x.subs, func(sub subscription) string { return sub.Topic }, func(sub subscription, _ ui.ListRow) { x.subscriptionRow(sub) }).
		Label("Subscriptions").
		Children(func() { ui.Text("No subscriptions").Style(muted) }).
		Style(s.Width(s.Fill), s.Grow(1))
}

func (x *session) subscriptionRow(sub subscription) {
	ui.Row().Style(itemStyle).Children(func() {
		ui.Text(sub.Topic).Style(widgets.OneLine, monospace, s.When(sub.muted, muted)).TooltipTruncated()
		ui.Text(fmt.Sprintf("QoS %d", sub.QoS)).Style(muted, s.FontSize(12), s.NoWrap(true))
		icon, action := widgets.IconBell, "Mute "
		if sub.muted {
			icon, action = widgets.IconBellOff, "Unmute "
		}
		widgets.IconButton(icon, action+sub.Topic, func() { x.toggleMute(sub.Topic) })
		widgets.IconButton(widgets.IconTrash, "Unsubscribe "+sub.Topic, func() { x.unsubscribe(sub.Topic) })
	})
}

// addSubscription は入力したトピックを購読する。失敗したら、直せるよう入力を残す。
func (x *session) addSubscription() {
	topic := strings.TrimSpace(x.topic.Peek())
	if x.state.Peek() != domain.StateConnected || topic == "" {
		return // Enter でも呼ばれるので、ボタンの無効化だけでは防げない。
	}
	typed := x.topic.Peek()
	clearTopic := func(ok bool) {
		if ok && x.topic.Peek() == typed { // 待つ間に次のトピックを打ち始めているかもしれない。
			x.topic.Set("")
		}
	}
	if slices.ContainsFunc(x.subs.Peek(), func(s subscription) bool { return s.Topic == topic }) {
		clearTopic(true)
		return
	}
	x.subscribe(topic, qosOf(x.qos.Peek()), clearTopic)
}
