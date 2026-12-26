// Package httpui は HTTP の画面を提供する。
package httpui

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

// defaultSplit は、レスポンスの欄の幅の割合 (%)。
const defaultSplit = 50

var (
	page  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(12), s.Padding(12))
	panel = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8))
	// line は、入りきらない分を次の行へ送る。
	line  = s.Of(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center))
	muted = s.Of(s.TextColor(s.Palette.TextMuted))
)

// Files はファイルを選ばせる。main スレッドで呼ばれ、やめたときは空を返す。
type Files interface {
	Open() (path string, err error)
	// Save の name は、最初に入れておくファイル名。
	Save(name string) (path string, err error)
}

// Requests はリクエストを送り、レスポンスを保存する。
type Requests interface {
	// Send は、ctx を取り消すと context.Canceled を返す。
	Send(ctx context.Context, req domain.Request) (domain.Response, error)
	// SaveBody は受け取った本文の全文を保存する。
	SaveBody(res *domain.Response, path string) error
}

// Stores は画面が読み書きする保存先。
type Stores struct {
	Nodes Nodes
	Last  LastRequest
}

// Screen は HTTP の画面。Signal は main スレッドだけで触る。
type Screen struct {
	c             *ui.Context
	requests      Requests
	files         Files
	last          LastRequest
	runner, saver async.Runner
	side          *sidebar
	draft         *draft
	// openID は開いているリクエスト。空なら、draft はどこにも保存しない下書き。
	openID *ui.Signal[string]
	// opening は、最後に開くよう頼まれたリクエスト。
	opening string
	// saved は最後に保存した内容。保存に失敗したら nil。
	saved      *domain.Request
	saveFailed *ui.Signal[saveError]
	// cancelSave は予約した自動保存を取り消す。
	cancelSave func()
	tab        *ui.Signal[int]
	// result は最後の送信の結果。まだ送っていないか、送っている途中なら nil。
	result *ui.Signal[*result]
	// sending は送っている途中の送信。なければ nil。
	sending *ui.Signal[*sending]
	// responseTab は、レスポンスの本文とヘッダーのどちらを見ているか。
	responseTab *ui.Signal[int]
	split       *ui.Signal[float32]
	// responseHidden は、レスポンスの欄を閉じているか。
	responseHidden *ui.Signal[bool]
}

// New は Screen を作る。runner は送信などを実行し、saver は保存先の読み書きを頼まれた順に実行する。
func New(requests Requests, files Files, stores Stores, runner, saver async.Runner) *Screen {
	sc := &Screen{
		requests: requests, files: files, last: stores.Last, runner: runner, saver: saver, draft: newDraft(),
		openID: ui.NewSignal(""), saveFailed: ui.NewSignal(saveError("")), cancelSave: func() {}, tab: ui.NewSignal(0),
		result: ui.NewSignal[*result](nil), sending: ui.NewSignal[*sending](nil), responseTab: ui.NewSignal(0),
		split: ui.NewSignal[float32](defaultSplit), responseHidden: ui.NewSignal(false),
	}
	sc.side = newSidebar(sc, stores.Nodes)
	return sc
}

// Sidebar は保存したリクエストの一覧を作り、読み込む。
func (sc *Screen) Sidebar() {
	sc.c = ui.Current()
	sc.side.view()
	lastID := ""
	ui.Watch(sc.openID.Get, func(id, _ string) {
		if id == lastID {
			return
		}
		lastID = id
		async.Run(sc.c, sc.saver, func() (struct{}, error) { return struct{}{}, sc.last.Save(id) }, func(_ struct{}, err error) {
			if err != nil {
				widgets.NotifyError(sc.c, "Failed to save the last request", err)
			}
		})
	})
}

// Main は本体を作る。
func (sc *Screen) Main() {
	sc.c = ui.Current()
	sc.autosave()
	ui.Column().Style(page).Children(func() {
		sc.saveBanner()
		sc.requestBar()
		ui.SplitPercent(sc.split, sc.requestTabs, sc.responseView).Second().Reset(defaultSplit).Collapsed(sc.responseHidden).
			Limits(ui.SplitLimits{FirstMin: 220, SecondMin: 180}).Label("Resize the response").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
	})
}

func (sc *Screen) requestBar() {
	d := sc.draft
	ui.Row().Style(line).Children(func() {
		ui.Select(d.method, domain.Methods).Label("Method").
			Style(s.Width(110), s.FontWeight(s.Bold), s.Dynamic(func() s.Attr { return s.TextColor(methodColor(d.method.Get())) }))
		ui.TextInput(d.url).Placeholder("https://api.example.com/endpoint").OnSubmit(sc.send).Label("URL").Style(s.Grow(1), s.MinWidth(200))
		ui.Show(func() bool { return sc.sending.Get() != nil },
			func() { ui.Button("Cancel").OnClick(sc.cancel) },
			func() { ui.PrimaryButton("Send").OnClick(sc.send) })
		label := func() string {
			if sc.responseHidden.Get() {
				return "Show the response"
			}
			return "Hide the response"
		}
		widgets.IconButton(widgets.IconPanelRight, "", func() { sc.responseHidden.Set(!sc.responseHidden.Peek()) }).Label(label).Tooltip(label)
	})
}
