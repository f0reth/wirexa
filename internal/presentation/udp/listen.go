package udpui

import (
	"errors"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/udp"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

const (
	// maxQueued は反映を待つ受信の上限、maxHistory は画面に残す受信の上限。
	maxQueued  = 500
	maxHistory = 500
)

var _ domain.Events = (*listenForm)(nil)

// session は待ち受け中のポート。待ち受けていなければゼロ値。
type session struct {
	encoding domain.PayloadEncoding
	port     int
}

// event は待ち受けの出来事。failure があれば port の待ち受けが止まったこと、なければ message の受信を表す。
type event struct {
	failure error
	message domain.Message
	port    int
}

// listenForm は待ち受けのフォームと受信の履歴。Events のメソッドだけは、どの goroutine からでも呼べる。
type listenForm struct {
	screen   *Screen
	listener Listener
	queue    *async.Queue[event]
	port     *ui.Signal[string]
	encoding *ui.Signal[domain.PayloadEncoding]
	active   *ui.Signal[session]
	busy     *ui.Signal[bool] // 開始か停止の途中
	problem  *ui.Signal[string]
	history  *ui.Signal[[]entry] // 新しい順
	lastID   int
	list     *ui.ListElement[entry, int]
	atTop    *ui.Signal[bool] // 履歴の上端を見ている
	dropped  *ui.Signal[int]
}

func newListenForm(sc *Screen) *listenForm {
	f := &listenForm{
		screen:   sc,
		port:     ui.NewSignal(""),
		encoding: ui.NewSignal(domain.EncodingText),
		active:   ui.NewSignal(session{}),
		busy:     ui.NewSignal(false),
		problem:  ui.NewSignal(""),
		history:  ui.NewSignalFunc([]entry(nil), nil),
		atTop:    ui.NewSignal(true),
		dropped:  ui.NewSignal(0),
	}
	f.queue = async.NewQueue(maxQueued, func(fn func()) { sc.c.Post(fn) }, f.apply)
	return f
}

// Received は受信を履歴に加える。
func (f *listenForm) Received(msg domain.Message) { f.queue.Push(event{message: msg}) }

// ListenFailed は待ち受けが止まったことを画面に出す。
func (f *listenForm) ListenFailed(port int, err error) {
	f.queue.PushAlways(event{port: port, failure: err})
}

func (f *listenForm) apply(events []event, dropped int) {
	var added []entry
	for i := range events {
		e := &events[i]
		if e.failure == nil {
			f.lastID++
			added = append(added, entry{Message: e.message, id: f.lastID})
			continue
		}
		if f.active.Peek().port == e.port {
			f.active.Set(session{})
		}
		f.fail(fmt.Sprintf("Stopped listening on port %d", e.port), e.failure)
	}
	if len(added) > 0 {
		if f.list != nil {
			// 上端を見ている間は新着を見せ、下を読んでいる間は読んでいる行を動かさない。
			first, _ := f.list.Visible()
			f.atTop.Set(first == 0)
		}
		f.history.Set(async.Prepend(f.history.Peek(), added, maxHistory))
	}
	f.dropped.Set(f.dropped.Peek() + dropped)
}

// fail は失敗を通知し、通知が消えた後も分かるようフォームにも残す。
func (f *listenForm) fail(title string, err error) {
	f.problem.Set(err.Error())
	widgets.NotifyError(f.screen.c, title, err)
}

func (f *listenForm) view() {
	ui.Row().Style(row).Children(func() {
		labeled("Port", func() ui.Element {
			return ui.TextInput(f.port).Placeholder("12345").OnSubmit(f.start).Style(s.Width(100))
		})
		labeled("Encoding", func() ui.Element { return encodingRadios(f.encoding) })
		ui.PrimaryButton(func() string {
			if f.busy.Get() && f.active.Get().port == 0 {
				return "Starting..."
			}
			return "Start Listening"
		}).Disabled(func() bool { return f.busy.Get() || f.active.Get().port != 0 }).OnClick(f.start)
	})
	ui.Show(func() bool { return f.problem.Get() != "" }, func() {
		ui.Text(f.problem).Label("Listen error").Style(s.TextColor(s.Palette.Danger))
	})
	ui.Show(func() bool { return f.active.Get().port != 0 }, func() {
		ui.Row().Style(row).Children(func() {
			ui.Text(func() string {
				a := f.active.Get()
				return fmt.Sprintf("Listening :%d (%s)", a.port, a.encoding)
			}).Style(s.TextColor(s.Palette.Success))
			ui.Button("Stop").Disabled(f.busy).OnClick(f.stop)
		})
	})
	f.logView()
}

func (f *listenForm) start() {
	if f.busy.Peek() || f.active.Peek().port != 0 {
		return // Enter でも呼ばれるので、ボタンの無効化だけでは防げない。
	}
	f.busy.Set(true)
	f.problem.Set("")
	want := session{port: number(f.port), encoding: f.encoding.Peek()}
	async.Run(f.screen.c, f.screen.runner, func() (session, error) {
		return want, f.listener.Start(want.port, want.encoding)
	}, func(started session, err error) {
		f.busy.Set(false)
		if err != nil {
			f.fail("Failed to start listening", err)
			return
		}
		f.active.Set(started)
	})
}

func (f *listenForm) stop() {
	f.busy.Set(true)
	port := f.active.Peek().port
	async.Run(f.screen.c, f.screen.runner, func() (struct{}, error) {
		return struct{}{}, f.listener.Stop(port)
	}, func(_ struct{}, err error) {
		f.busy.Set(false)
		// 閉じるときに失敗しても、サービスはもう待ち受けていない。
		f.active.Set(session{})
		// 押すのと同時に自分で止まっていた場合は、止まった理由が ListenFailed で届く。
		if _, gone := errors.AsType[*cmn.NotFoundError](err); err != nil && !gone {
			f.fail("Failed to stop listening", err)
		}
	})
}
