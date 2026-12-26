// Package udpui は UDP の画面を提供する。
package udpui

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/udp"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/saved"
)

// sendTab は送信のタブの番号。
const sendTab = 0

var (
	page  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(12), s.Padding(12))
	panel = s.Of(s.Width(s.Fill), s.Grow(1), s.Gap(12))
	// row は、入りきらない分を次の行へ送る。
	row   = s.Of(s.Width(s.Fill), s.Wrap(true), s.Gap(12), s.Align(s.Center))
	muted = s.Of(s.TextColor(s.Palette.TextMuted))
)

// Sender はパケットを送信する。
type Sender interface {
	Send(req *domain.SendRequest) (int, error)
}

// Listener はパケットを待ち受ける。
type Listener interface {
	Start(port int, encoding domain.PayloadEncoding) error
	Stop(port int) error
}

// Screen は UDP の画面。Signal は main スレッドだけで触る。
type Screen struct {
	c       *ui.Context
	runner  async.Runner
	tab     *ui.Signal[int]
	send    *sendForm
	listen  *listenForm
	targets *targetList
}

// New は Screen を作る。listen は、待ち受けの出来事を events に知らせる Listener を作る。
// runner は送信と待ち受けの操作を実行し、saver は送信先の読み書きを頼まれた順に実行する。
func New(sender Sender, listen func(events domain.Events) Listener, targets saved.Store[domain.Target], runner, saver async.Runner) *Screen {
	sc := &Screen{runner: runner, tab: ui.NewSignal(sendTab)}
	sc.send = newSendForm(sc, sender)
	sc.listen = newListenForm(sc)
	sc.listen.listener = listen(sc.listen)
	sc.targets = newTargetList(targets, saver, sc.send, sc.tab)
	return sc
}

// Sidebar は送信先の一覧を作り、保存した送信先を読み込む。
func (sc *Screen) Sidebar() { sc.targets.view() }

// Main は本体を作る。
func (sc *Screen) Main() {
	sc.c = ui.Current()
	ui.Column().Style(page).Children(func() {
		ui.Tabs(sc.tab, "Send", "Listen").Label("UDP")
		ui.TabPanels(sc.tab, sc.send.view, sc.listen.view).Style(panel)
	})
}

// labeled は見出しと、その右に置く入力欄を作る。
func labeled(text string, control func() ui.Element) ui.Element {
	return ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		label := ui.Text(text).Style(muted)
		control().LabelledBy(label)
	})
}

// encodingRadios はエンコーディングを選ばせる。
func encodingRadios(encoding *ui.Signal[domain.PayloadEncoding]) ui.Element {
	return ui.RadioGroup(func() {
		for _, e := range []domain.PayloadEncoding{domain.EncodingText, domain.EncodingJSON, domain.EncodingFixed} {
			ui.Radio(encoding, e, string(e))
		}
	}).Style(s.Direction(s.Horizontal), s.Gap(16))
}

// number は入力欄の数字を読む。読めなければ 0 を返し、範囲の誤りとしてサービスに拒否させる。
func number(text *ui.Signal[string]) int {
	n, err := strconv.Atoi(strings.TrimSpace(text.Get()))
	if err != nil {
		return 0
	}
	return n
}
