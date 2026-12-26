package mqttui

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

const (
	// messageHeight は一覧の 1 行の高さ。
	messageHeight = 52
	// maxPreview と maxDetail は、一覧と詳細に出すバイト数の上限。
	maxPreview = 200
	maxDetail  = 16 * 1024
)

var messageStyle = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(2), s.Padding(6, 8), s.Justify(s.Center))

// topicColor はトピックごとに違う色を返す。明暗どちらの背景でも見える明るさにする。
func topicColor(topic string) s.Color {
	hash := uint32(0)
	for _, b := range []byte(topic) {
		hash = hash*31 + uint32(b)
	}
	return s.Oklch(0.65, 0.16, float32(hash%360))
}

// topicDot はトピックを色で見分けられるようにする。
func topicDot(topic string) {
	ui.Row().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(topicColor(topic)))
}

// preview は一覧に 1 行で出す文字列を返す。
func preview(payload []byte) string {
	if !utf8.Valid(payload) {
		return fmt.Sprintf("[binary %d bytes]", len(payload))
	}
	text, cut := widgets.Shorten(string(payload), maxPreview)
	if cut {
		text += "…"
	}
	return strings.Join(strings.Fields(text), " ")
}

// payloadText はペイロードの全体を文字列にする。JSON は整形し、文字として読めなければ区切りのない 16 進にする。
func payloadText(payload []byte) string {
	if !utf8.Valid(payload) {
		return hex.EncodeToString(payload)
	}
	if formatted, ok := cmn.FormatJSON(payload); ok {
		return formatted
	}
	return string(payload)
}

func (x *session) messagesView() {
	visible := ui.NewMemoFunc(func() []entry { return filterHistory(x.history.Get(), x.filter.Get()) }, nil)
	ui.Row().Style(row).Children(func() {
		ui.Text(func() string {
			title := fmt.Sprintf("Messages (%d)", len(visible.Get()))
			if n := x.screen.dropped.Get(); n > 0 {
				title += fmt.Sprintf(", %d dropped", n)
			}
			return title
		}).Style(heading, s.NoWrap(true))
		ui.SelectNamed(x.filter, func() []string {
			return append([]string{""}, filterTopics(x.subs.Get(), x.history.Get())...)
		}, func(topic string) string {
			if topic == "" {
				return "All topics"
			}
			return topic
		}).Label("Filter by topic").Style(s.Width(180))
		ui.Toggle(x.follow, "Auto").Tooltip("Always show the latest message")
		ui.Button("Clear").OnClick(x.clear)
	})
	x.list = ui.List(visible, func(e entry) int { return e.id }, func(e entry, _ ui.ListRow) { messageRow(e) }).
		RowHeight(messageHeight).Select(x.selected).SelectionColor(s.Palette.SurfacePressed).
		RowLabel(func(e entry) string { return e.Topic }).Label("Messages")
	x.list.KeepOffset(x.atTop)
	x.list.Children(func() { ui.Text("No messages yet").Style(muted) })
	x.list.Style(s.Width(s.Fill), s.Grow(1))
	list := x.list
	ui.OnCleanup(func() {
		if x.list == list {
			x.list = nil
		}
	})
	ui.Watch(x.selected.Get, func(id, _ int) {
		history := x.history.Peek()
		if i := slices.IndexFunc(history, func(e entry) bool { return e.id == id }); i >= 0 {
			x.detail.Set(&history[i])
		}
	})
	// Auto の間は、絞り込んだ中で最も新しいものを選び続ける。
	ui.Watch(func() int {
		if v := visible.Get(); x.follow.Get() && len(v) > 0 {
			return v[0].id
		}
		return 0
	}, func(id, _ int) {
		if id != 0 {
			x.selected.Set(id)
			list.ScrollTo(0, s.Start)
		}
	})
}

// watchTop は、受信を加える前に、一覧の上端を見ているかを覚える。
// 上端を見ている間は新着を見せ、下を読んでいる間は読んでいる行を動かさない。
func (x *session) watchTop() {
	if x.list != nil {
		first, _ := x.list.Visible()
		x.atTop.Set(first == 0)
	}
}

func (x *session) clear() {
	x.setHistory(nil)
	x.selected.Set(0)
	x.detail.Set(nil)
	x.screen.dropped.Set(0)
}

func messageRow(e entry) {
	ui.Column().Style(messageStyle).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			topicDot(e.Topic)
			ui.Text(e.Topic).Style(widgets.OneLine)
			ui.Text(e.Time.Format(widgets.TimeFormat)).Style(muted, s.FontSize(12), s.NoWrap(true))
		})
		ui.Text(preview(e.Payload)).Style(widgets.OneLine, monospace, muted)
	})
}

// detailView は選んだメッセージを出す。履歴から消えても、別のものを選ぶまで残す。
func (x *session) detailView() {
	ui.DynamicOn(x.detail.Get, func(e *entry) {
		if e == nil {
			ui.Text("Select a message to view details").Style(muted)
			return
		}
		ui.Row().Style(row).Children(func() {
			ui.Text(e.Topic).Style(monospace, s.Grow(1), s.MinWidth(0)).Selectable()
			ui.Text(e.Time.Format(widgets.TimeFormat)).Style(muted)
			ui.Text(fmt.Sprintf("QoS %d", e.QoS)).Style(muted)
			if e.Retained {
				ui.Text("Retained").Style(muted)
			}
			ui.Text(fmt.Sprintf("%d bytes", len(e.Payload))).Style(muted)
			ui.Button("Copy payload").OnClick(func() { widgets.Copy(x.screen.c, payloadText(e.Payload)) })
		})
		text, cut := widgets.HexDump(e.Payload, maxDetail)
		if utf8.Valid(e.Payload) {
			text, cut = widgets.Shorten(payloadText(e.Payload), maxDetail)
		}
		if cut {
			ui.Text(fmt.Sprintf("Only the first %d bytes are shown. Copy to get all.", maxDetail)).Style(muted)
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Text(text).Style(s.Width(s.Fill), monospace).Selectable()
		})
	})
}
