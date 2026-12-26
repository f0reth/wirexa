// Package saved は、保存したものを選び、並べ替え、削除する一覧を提供する。
package saved

import (
	"context"
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

var (
	rowStyle     = s.Of(s.Width(s.Fill), s.Gap(8), s.Padding(6, 8), s.Align(s.Center))
	oneLine      = s.Of(s.Width(s.Fill), s.NoWrap(true))
	mutedStyle   = s.Of(s.TextColor(s.Palette.TextMuted))
	actionsStyle = s.Of(s.Gap(4), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
)

// Store は T の保存先。変更する操作は、変更した後の一覧を返す。
type Store[T any] interface {
	List(ctx context.Context) ([]T, error)
	// Save は item を保存する。ID が空なら、新しいものとして末尾に加える。
	Save(ctx context.Context, item T) ([]T, error)
	Delete(ctx context.Context, id string) ([]T, error)
	Move(ctx context.Context, id, beforeID string) ([]T, error)
}

// Kind は一覧に並べるものの種類。
type Kind[T any] struct {
	ID    func(item T) string
	Title func(item T) string
	// Detail は 2 行目に出す文字列。空か nil なら 1 行だけにする。
	Detail func(item T) string
	// Leading は行の左端を作る。nil でもよい。
	Leading func(item T)
	// Edit は編集を始める。nil なら編集のボタンを出さない。
	Edit func(item T)
	// Deleted は削除した後に呼ばれる。nil でもよい。
	Deleted func(item T)
	Noun    string // 画面に出す名前の単数形。複数形は s を付けたもの
}

// List は保存したものの一覧。
type List[T comparable] struct {
	Items *ui.Signal[[]T]
	// Selected は選んでいるものの ID。なければ空。
	Selected *ui.Signal[string]
	c        *ui.Context
	store    Store[T]
	saver    async.Runner
	deleting *ui.Signal[bool]
	doomed   *ui.Signal[T] // 削除してよいか尋ねているもの
	kind     Kind[T]
}

// New は List を作る。saver は読み書きを頼まれた順に実行する。
func New[T comparable](kind Kind[T], store Store[T], saver async.Runner) *List[T] {
	var none T
	return &List[T]{
		Items:    ui.NewSignalFunc([]T(nil), nil),
		Selected: ui.NewSignal(""),
		store:    store,
		saver:    saver,
		deleting: ui.NewSignal(false),
		doomed:   ui.NewSignal(none),
		kind:     kind,
	}
}

// View は一覧を作り、保存したものを読み込む。
func (l *List[T]) View() {
	l.c = ui.Current()
	noun := l.kind.Noun
	ui.List(l.Items, l.kind.ID, l.row).
		Select(l.Selected).SelectionColor(s.Palette.SurfacePressed).RowLabel(l.kind.Title).Label("Saved "+noun+"s").
		Reorder(l.move).
		Children(func() { ui.Text("No " + noun + "s yet").Style(mutedStyle) }).
		Style(s.Width(s.Fill), s.Grow(1))
	ui.AlertDialog(l.deleting, "Delete "+noun+"?",
		func() string {
			return fmt.Sprintf("“%s” will be deleted. This cannot be undone.", l.kind.Title(l.doomed.Get()))
		},
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Delete", Destructive: true, OnClick: func() { l.remove(l.doomed.Peek()) }},
	)
	l.change("Failed to load "+noun+"s", l.store.List, func(error) {})
}

func (l *List[T]) row(item T, r ui.ListRow) {
	name := l.kind.Noun + " " + l.kind.Title(item)
	r.Element().Group()
	ui.Row().Style(rowStyle).Children(func() {
		if l.kind.Leading != nil {
			l.kind.Leading(item)
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(l.kind.Title(item)).Style(oneLine)
			if l.kind.Detail == nil {
				return
			}
			if detail := l.kind.Detail(item); detail != "" {
				ui.Text(detail).Style(oneLine, mutedStyle, s.FontSize(12))
			}
		})
		ui.Row().Style(actionsStyle).Children(func() {
			if l.kind.Edit != nil {
				widgets.IconButton(widgets.IconPencil, "Edit "+name, func() { l.kind.Edit(item) })
			}
			widgets.IconButton(widgets.IconTrash, "Delete "+name, func() {
				l.doomed.Set(item)
				l.deleting.Set(true)
			})
		})
	})
}

// Find は ID で探す。
func (l *List[T]) Find(id string) (T, bool) {
	items := l.Items.Peek()
	i := slices.IndexFunc(items, func(item T) bool { return l.kind.ID(item) == id })
	if i < 0 {
		var none T
		return none, false
	}
	return items[i], true
}

// Save は item を保存する。done は保存したものを受け取る。新しいものには ID が付いている。
func (l *List[T]) Save(item T, done func(saved T, err error)) {
	l.change("Failed to save "+l.kind.Noun, func(ctx context.Context) ([]T, error) {
		return l.store.Save(ctx, item)
	}, func(err error) {
		if items := l.Items.Peek(); err == nil && l.kind.ID(item) == "" {
			item = items[len(items)-1]
		}
		done(item, err)
	})
}

func (l *List[T]) remove(item T) {
	id := l.kind.ID(item)
	l.change("Failed to delete "+l.kind.Noun, func(ctx context.Context) ([]T, error) {
		return l.store.Delete(ctx, id)
	}, func(err error) {
		if err != nil {
			return
		}
		if l.Selected.Peek() == id {
			l.Selected.Set("")
		}
		if l.kind.Deleted != nil {
			l.kind.Deleted(item)
		}
	})
}

// move は rows の行を to の行の前へ動かす。選べるのは 1 行なので、rows も 1 つ。
func (l *List[T]) move(rows []int, to int) {
	items := l.Items.Peek()
	id, before := l.kind.ID(items[rows[0]]), ""
	if to < len(items) {
		before = l.kind.ID(items[to])
	}
	l.change("Failed to move "+l.kind.Noun, func(ctx context.Context) ([]T, error) {
		return l.store.Move(ctx, id, before)
	}, func(error) {})
}

// change は work を順に実行し、返った一覧を表示する。失敗は title で知らせる。
func (l *List[T]) change(title string, work func(ctx context.Context) ([]T, error), done func(err error)) {
	async.Run(l.c, l.saver, func() ([]T, error) { return work(context.Background()) }, func(items []T, err error) {
		if err != nil {
			widgets.NotifyError(l.c, title, err)
		} else {
			l.Items.Set(items)
		}
		done(err)
	})
}
