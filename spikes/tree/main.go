// Package main はツリーの D&D が実用になるかを確かめるスパイク (S3)。
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	rowHeight = 28
	// expandDelay は閉じたフォルダーの上で止まってから開くまでの時間。
	expandDelay = 600 * time.Millisecond
	// ドラッグ中に端へ近づくと scrollEvery ごとに scrollStep だけ送る。
	scrollEdge  = 28
	scrollStep  = 10
	scrollEvery = 16 * time.Millisecond
)

const checklist = "確認: ①フォルダーの真ん中へ落とす＝中へ ②行の上端・下端へ落とす＝前後へ (青い線) " +
	"③下の余白へ落とす＝最上位の末尾 ④閉じたフォルダーの上で止まると開く ⑤上下の端でスクロール ⑥Escで取り消し ⑦自分の中へは落とせない"

var (
	page  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8), s.Padding(12))
	muted = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	line  = s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Height(2), s.Background(s.Palette.Accent))
	into  = s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Accent), s.Radius(4))
)

// dragged はドラッグ中のノード。
type dragged struct{ id string }

// hover は今の落とす場所。id が "" なら、どこにも落とせない。
type hover struct {
	id string
	z  zone
}

// app は画面の状態。
type app struct {
	nodes  *ui.Signal[forest]
	open   *ui.Set[string]
	chosen *ui.Signal[string]
	target *ui.Signal[hover]
	last   *ui.Signal[string]
	list   ui.Element
	scroll func(dy float32)

	cancelExpand func()
	cancelScroll func()
}

func newApp(nodes forest) *app {
	return &app{
		nodes:  ui.NewSignalFunc(nodes, nil),
		open:   ui.NewSet("f1", "f2"),
		chosen: ui.NewSignal(""),
		target: ui.NewSignal(hover{}),
		last:   ui.NewSignal(""),

		cancelExpand: func() {},
		cancelScroll: func() {},
	}
}

func (a *app) view() {
	c := ui.Current()
	ui.Column().Style(page).Children(func() {
		ui.Text(checklist).Style(muted)
		// ツリーは行の高さぶんしか場所を取らないので、余白への落下は外側で受ける。
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).
			Ref(&a.list).
			OnDrop(func(d dragged, _ ui.Point) { a.drop(d.id, place{}) }).
			Children(func() {
				tree := ui.Tree(
					func() []node { return a.nodes.Get().children("") },
					func(n node) string { return n.ID },
					func(n node) []node { return a.nodes.Get().children(n.ID) },
					func(n node, r ui.TreeRow) { a.row(c, n, r) },
				).RowHeight(rowHeight).Select(a.chosen).Expanded(a.open).
					RowLabel(func(n node) string { return n.Name }).Label("Collections")
				a.scroll = func(dy float32) { tree.ScrollBy(dy) }
			})
		ui.Text(a.last).Style(muted)
	})
}

// row は 1 行の中身と、ドラッグの元・落とす先としての動きを作る。
func (a *app) row(c *ui.Context, n node, r ui.TreeRow) {
	el := r.Element()
	el.Drag(dragged{n.ID}).
		// 選択色の写しは落とす場所の線と枠を隠すので、薄い地の色にする。
		DragLook(s.Opacity(0.55), s.Background(s.Palette.SurfaceHover), s.Radius(4)).
		OnDragging(func(on bool) {
			if !on {
				a.leave()
			}
		}).
		OnDragMove(func(d dragged, at ui.Point) { a.over(c, d.id, n, el, at) }).
		OnDragOver(func(_ dragged, in bool) {
			if !in {
				a.leave()
			}
		}).
		OnDrop(func(d dragged, at ui.Point) {
			z := zoneOf(n, el, at)
			a.drop(d.id, a.nodes.Peek().placeAt(n.ID, z, a.open.Has(n.ID)))
		})

	is := func(z zone) func() bool {
		return func() bool { return a.target.Get() == hover{id: n.ID, z: z} }
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Dynamic(func() s.Attr {
		if is(zoneInto)() {
			return into
		}
		return s.Attr{}
	})).Children(func() {
		icon := "REQ "
		if n.Folder {
			icon = "DIR "
		}
		ui.Text(icon).Style(muted)
		ui.Text(n.Name).Style(s.NoWrap(true))
		ui.Show(is(zoneBefore), func() { ui.Box().Style(line, s.Top(0)) }, nil)
		ui.Show(is(zoneAfter), func() { ui.Box().Style(line, s.Bottom(0)) }, nil)
	})
}

func zoneOf(n node, el ui.Element, at ui.Point) zone {
	_, y, _ := el.WindowToLocal(at.X, at.Y)
	return zoneAt(n.Folder, y/rowHeight)
}

// over はドラッグが行 n の上を動くたびに、落とす場所の表示・自動で開く・自動スクロールを更新する。
func (a *app) over(c *ui.Context, id string, n node, el ui.Element, at ui.Point) {
	f := a.nodes.Peek()
	next := hover{id: n.ID, z: zoneOf(n, el, at)}
	if !f.allowed(id, f.placeAt(n.ID, next.z, a.open.Has(n.ID))) {
		next = hover{}
	}
	if next != a.target.Peek() {
		a.cancelExpand()
		if next.z == zoneInto && next.id != "" && !a.open.Has(n.ID) {
			a.cancelExpand = c.After(expandDelay, func() { a.open.Add(n.ID) })
		}
		a.target.Set(next)
	}

	a.cancelScroll()
	box := a.list.Bounds()
	switch {
	case at.Y < box.Y+scrollEdge:
		a.keepScrolling(c, -scrollStep)
	case at.Y > box.Y+box.H-scrollEdge:
		a.keepScrolling(c, scrollStep)
	}
}

// keepScrolling は、マウスが止まっていても端にいる間は送り続ける。
func (a *app) keepScrolling(c *ui.Context, dy float32) {
	a.cancelScroll = c.After(scrollEvery, func() {
		a.scroll(dy)
		a.keepScrolling(c, dy)
	})
}

// leave は落とす場所の表示と、予約した動きを消す。
func (a *app) leave() {
	a.cancelExpand()
	a.cancelScroll()
	a.target.Set(hover{})
}

func (a *app) drop(id string, p place) {
	a.leave()
	next, ok := a.nodes.Peek().move(id, p)
	if !ok {
		a.last.Set("移動できない場所")
		return
	}
	a.nodes.Set(next)
	if p.Parent != "" {
		a.open.Add(p.Parent)
	}
	a.last.Set(fmt.Sprintf("%s → 親 %q の %q の前", id, p.Parent, p.Before))
}

// sample は入れ子と、スクロールが要る数のノードを作る。
func sample() forest {
	f := forest{
		{ID: "f1", Name: "ユーザー API", Folder: true},
		{ID: "r1", Parent: "f1", Name: "一覧"},
		{ID: "f2", Parent: "f1", Name: "管理", Folder: true},
		{ID: "r2", Parent: "f2", Name: "削除"},
		{ID: "r3", Parent: "f1", Name: "作成"},
		{ID: "f3", Name: "空のフォルダー", Folder: true},
		{ID: "r4", Name: "最上位のリクエスト"},
	}
	for i := range 40 {
		f = append(f, node{ID: fmt.Sprintf("x%d", i), Name: fmt.Sprintf("リクエスト %d", i)})
	}
	return f
}

func main() {
	a := newApp(sample())
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "Wirexa Spike Tree", Width: 640, Height: 720, Content: ui.View(a.view)})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
