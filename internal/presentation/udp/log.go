package udpui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/udp"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

// maxShown は 1 件について画面に出すバイト数の上限。
const maxShown = 4096

var entryStyle = s.Of(s.Width(s.Fill), s.Gap(4), s.Padding(8, 0))

// entry は履歴の 1 件。id は届いた順の番号。
type entry struct {
	domain.Message
	id int
}

func (f *listenForm) logView() {
	ui.Row().Style(row).Children(func() {
		ui.Text(func() string {
			title := fmt.Sprintf("Received (%d)", len(f.history.Get()))
			if n := f.dropped.Get(); n > 0 {
				title += fmt.Sprintf(", %d dropped", n)
			}
			return title
		})
		ui.Button("Clear").OnClick(func() {
			f.history.Set(nil)
			f.dropped.Set(0)
		})
	})
	f.list = ui.List(f.history, func(e entry) int { return e.id }, func(e entry, _ ui.ListRow) { f.entryView(e) }).
		EstimatedRowHeight(60).Label("Received messages")
	f.list.KeepOffset(f.atTop)
	f.list.Children(func() { ui.Text("No messages received yet").Style(muted) })
	f.list.Style(s.Width(s.Fill), s.Grow(1))
}

func (f *listenForm) entryView(e entry) {
	ui.Column().Style(entryStyle).Children(func() {
		ui.Row().Style(row).Children(func() {
			ui.Text(e.Time.Format(widgets.TimeFormat)).Style(muted)
			ui.Text(e.RemoteAddr).Style(muted)
			ui.Text(fmt.Sprintf("%d bytes", len(e.Data))).Style(muted)
			ui.Button("Copy").OnClick(func() { widgets.Copy(f.screen.c, domain.FormatPayload(e.Data, e.Encoding)) })
		})
		text, cut := shownText(e.Message)
		ui.Text(text).Style(s.Width(s.Fill), s.Font("monospace"), s.FontSize(13)).Selectable()
		if cut {
			ui.Text(fmt.Sprintf("Only the first %d bytes are shown. Copy to get all.", maxShown)).Style(muted)
		}
	})
}

// shownText は画面に出す文字列と、途中までにしたかを返す。
func shownText(msg domain.Message) (text string, cut bool) {
	if domain.IsBinary(msg.Data, msg.Encoding) {
		return widgets.HexDump(msg.Data, maxShown)
	}
	return widgets.Shorten(domain.FormatPayload(msg.Data, msg.Encoding), maxShown)
}
