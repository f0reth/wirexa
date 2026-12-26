package httpui

import (
	"context"
	"reflect"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

// saveDelay は、編集が止まってから保存するまでの時間。
const saveDelay = 500 * time.Millisecond

// LastRequest は、開いていたリクエストの ID を次の起動のために保存する。main スレッドの外で呼ばれる。
type LastRequest interface {
	Load() (string, error)
	Save(id string) error
}

// saveError は保存の失敗。文字列にして比べられるようにする。
type saveError string

// restore は、前回開いていたリクエストを開く。
func (sc *Screen) restore() {
	async.Run(sc.c, sc.saver, sc.last.Load, func(id string, err error) {
		if err != nil {
			widgets.NotifyError(sc.c, "Failed to restore the last request", err)
			return
		}
		if sc.openID.Peek() == "" && sc.side.selected.Peek() == "" && sc.side.tree.Peek().isRequest(id) {
			sc.side.selected.Set(id)
			sc.side.reveal(id)
		}
	})
}

// open は id のリクエストを開く。今のリクエストの保存に失敗したら、入力を失わないように開かない。
func (sc *Screen) open(id string) {
	sc.opening = id
	if id == sc.openID.Peek() {
		return
	}
	sc.cancelSave()
	old, req := sc.openID.Peek(), sc.draft.request()
	dirty := sc.unsaved(&req)
	type loaded struct {
		nodes   []domain.Node
		request domain.Request
		saved   bool
	}
	async.Run(sc.c, sc.saver, func() (out loaded, err error) {
		if dirty {
			if out.nodes, err = sc.side.nodes.UpdateRequest(context.Background(), old, &req); err != nil {
				return out, err
			}
		}
		out.saved = true
		out.request, err = sc.side.nodes.Request(context.Background(), id)
		return out, err
	}, func(out loaded, err error) {
		if sc.openID.Peek() != old { // 待っている間に、前のリクエストが消えた。
			if sc.opening == id {
				sc.open(id)
			}
			return
		}
		if dirty {
			sc.savedAs(&req, out.nodes, out.saved, err)
		}
		if sc.opening != id {
			return
		}
		if err != nil {
			if out.saved {
				widgets.NotifyError(sc.c, "Failed to open the request", err)
			}
			sc.opening = old
			sc.side.selected.Set(old)
			return
		}
		if now := sc.draft.request(); old != "" && !reflect.DeepEqual(now, req) {
			sc.open(id) // 待っている間に編集した分も保存する。
			return
		}
		sc.load(id, &out.request)
	})
}

// load は r を編集の欄に入れる。前のリクエストの送信とレスポンスは片付ける。
func (sc *Screen) load(id string, r *domain.Request) {
	sc.cancelSave()
	sc.cancel()
	sc.show(nil)
	sc.openID.Set(id)
	sc.saveFailed.Set("")
	sc.draft.load(r)
	saved := sc.draft.request()
	sc.saved = &saved
}

// closeRequest は、消えたリクエストを保存せずに、何も開いていない状態に戻す。
func (sc *Screen) closeRequest() {
	r := domain.NewRequest()
	if sc.opening == sc.openID.Peek() { // 別のものを開く途中なら、それを続ける。
		sc.opening = ""
	}
	sc.load("", &r)
}

// unsaved は、req が開いているリクエストのまだ保存していない内容かを返す。
func (sc *Screen) unsaved(req *domain.Request) bool {
	return sc.openID.Peek() != "" && (sc.saved == nil || !reflect.DeepEqual(req, sc.saved))
}

// Save は、まだ保存していない編集を保存の列に入れる。
func (sc *Screen) Save() {
	sc.cancelSave()
	id, req := sc.openID.Peek(), sc.draft.request()
	if !sc.unsaved(&req) {
		return
	}
	sc.saved = &req
	async.Run(sc.c, sc.saver, func() ([]domain.Node, error) {
		return sc.side.nodes.UpdateRequest(context.Background(), id, &req)
	}, func(nodes []domain.Node, err error) {
		if sc.openID.Peek() == id {
			sc.savedAs(&req, nodes, err == nil, err)
		}
	})
}

// savedAs は、開いているリクエストを保存した結果を反映する。
func (sc *Screen) savedAs(req *domain.Request, nodes []domain.Node, ok bool, err error) {
	if !ok {
		sc.saved = nil // 次の機会にもう一度保存する。
		sc.saveFailed.Set(saveError(err.Error()))
		return
	}
	sc.saved = req
	sc.saveFailed.Set("")
	sc.side.show(nodes)
}

// autosave は、編集が止まったら保存する。
func (sc *Screen) autosave() {
	edits := 0
	ui.Watch(func() int {
		sc.draft.request()
		sc.draft.composing()
		edits++
		return edits
	}, func(int, int) {
		sc.cancelSave()
		// エディターは変換中の文字も本文に入れるので、確定するまで待つ。
		if !sc.draft.composing() {
			sc.cancelSave = sc.c.After(saveDelay, sc.Save)
		}
	})
}

// saveBanner は、保存の失敗を、次に成功するまで知らせる。
func (sc *Screen) saveBanner() {
	ui.Show(func() bool { return sc.saveFailed.Get() != "" }, func() {
		ui.Row().Style(line).Children(func() {
			ui.Text(func() string { return "Save failed: " + string(sc.saveFailed.Get()) }).
				Style(s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Danger))
			ui.Button("Save again").OnClick(sc.Save)
		})
	})
}
