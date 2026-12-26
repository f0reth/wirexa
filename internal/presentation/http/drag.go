package httpui

import (
	"context"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// expandDelay は、閉じたフォルダーの上で止まってから開くまでの時間。
const expandDelay = 600 * time.Millisecond

var (
	dropLine = s.Of(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Height(2), s.Background(s.Palette.Accent))
	dropInto = s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Accent), s.Radius(4))
)

// dragged はドラッグしているもの。
type dragged struct{ id string }

// zone は、行のどこに落とすか。
type zone int

const (
	zoneBefore zone = iota
	zoneInto
	zoneAfter
)

// hover は今の落とす場所。id が空なら、どこにも落とせない。
type hover struct {
	id   string
	zone zone
}

// place は移動先。parentID の中の、beforeID の前に置く。beforeID が空なら末尾に置く。
type place struct{ parentID, beforeID string }

// zoneAt は、行の中の高さの割合 (0〜1) から落とす場所を決める。
// フォルダーは上下の 4 分の 1 を前後、真ん中を中とし、リクエストは半分ずつにする。
func zoneAt(folder bool, ratio float32) zone {
	switch {
	case folder && ratio >= 0.25 && ratio <= 0.75:
		return zoneInto
	case ratio < 0.5:
		return zoneBefore
	default:
		return zoneAfter
	}
}

// placeAt は h に落としたときの移動先を返す。
func (t *tree) placeAt(h hover, expanded bool) place {
	parentID := t.byID[h.id].ParentID
	switch {
	case h.zone == zoneBefore:
		return place{parentID, h.id}
	case h.zone == zoneInto:
		return place{h.id, ""}
	case expanded && len(t.kids[h.id]) > 0: // 開いているフォルダーの下端は、見た目どおり最初の子の前にする。
		return place{h.id, t.kids[h.id][0].ID}
	default:
		return place{parentID, t.next(h.id)}
	}
}

// next は、同じ親の中で id の次にあるものを返す。なければ空を返す。
func (t *tree) next(id string) string {
	siblings := t.kids[t.byID[id].ParentID]
	i := slices.IndexFunc(siblings, func(n domain.Node) bool { return n.ID == id })
	if i+1 < len(siblings) {
		return siblings[i+1].ID
	}
	return ""
}

// inside は、id が rootID 自身か、その中にあるかを返す。
func (t *tree) inside(id, rootID string) bool {
	for ; id != ""; id = t.byID[id].ParentID {
		if id == rootID {
			return true
		}
	}
	return false
}

// dragRow は、行 n をドラッグの元と落とす先にする。
func (b *sidebar) dragRow(n domain.Node, el ui.Element) {
	el.Drag(dragged{n.ID}).
		// 選択の色の写しは落とす場所の線と枠を隠すので、薄い地の色にする。
		DragLook(s.Opacity(0.55), s.Background(s.Palette.SurfaceHover), s.Radius(4)).
		OnDragMove(func(d dragged, at ui.Point) { b.dragOver(d.id, n, el, at) }).
		OnDragOver(func(_ dragged, in bool) { // 落としたときも、やめたときも in は false になる。
			if !in {
				b.endDrag()
			}
		}).
		OnDrop(func(d dragged, at ui.Point) {
			b.drop(d.id, b.tree.Peek().placeAt(hoverAt(n, el, at), b.expanded.PeekHas(n.ID)))
		})
}

// dropMarks は、行 n に落とす場所の線を引く。
func (b *sidebar) dropMarks(n domain.Node) {
	at := func(z zone) func() bool { return func() bool { return b.target.Get() == hover{n.ID, z} } }
	ui.Show(at(zoneBefore), func() { ui.Box().Style(dropLine, s.Top(0)) })
	ui.Show(at(zoneAfter), func() { ui.Box().Style(dropLine, s.Bottom(0)) })
}

func hoverAt(n domain.Node, el ui.Element, at ui.Point) hover {
	_, y, _ := el.WindowToLocal(at.X, at.Y)
	return hover{n.ID, zoneAt(n.Folder, y/rowHeight)}
}

// dragOver は、id のドラッグが行 n の上を動くたびに呼ばれる。
func (b *sidebar) dragOver(id string, n domain.Node, el ui.Element, at ui.Point) {
	t, expanded := b.tree.Peek(), b.expanded.PeekHas(n.ID)
	next := hoverAt(n, el, at)
	if t.inside(t.placeAt(next, expanded).parentID, id) { // 自分の中へは動かせない。
		next = hover{}
	}
	if next == b.target.Peek() {
		return
	}
	b.target.Set(next)
	b.cancelExpand()
	if next.id != "" && next.zone == zoneInto && !expanded {
		b.cancelExpand = b.screen.c.After(expandDelay, func() { b.expanded.Add(n.ID) })
	}
}

// endDrag は、落とす場所の表示と予約した開く動きを消す。
func (b *sidebar) endDrag() {
	b.cancelExpand()
	b.target.Set(hover{})
}

// drop は id を p へ動かす。
func (b *sidebar) drop(id string, p place) {
	t := b.tree.Peek()
	if t.inside(p.parentID, id) || p.beforeID == id || (p == place{t.byID[id].ParentID, t.next(id)}) {
		return // 動かせないか、今の場所。
	}
	b.change("Failed to move", func(ctx context.Context) ([]domain.Node, error) {
		return b.nodes.Move(ctx, id, p.parentID, p.beforeID)
	}, func() {
		if p.parentID != "" {
			b.expanded.Add(p.parentID)
		}
	})
}
