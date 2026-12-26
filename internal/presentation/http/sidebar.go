package httpui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

const rowHeight = 28

// methodNames は、一覧の幅に入りきらないメソッドの短い名前。
var methodNames = map[string]string{"DELETE": "DEL", "OPTIONS": "OPT"}

// Nodes は保存したフォルダーとリクエストを扱う。並びが変わる操作は、変えた後の一覧を返す。
type Nodes interface {
	List(ctx context.Context) ([]domain.Node, error)
	// Add は親の末尾に加え、付けた ID を返す。req が nil ならフォルダーにする。
	Add(ctx context.Context, parentID, name string, req *domain.Request) (string, []domain.Node, error)
	Rename(ctx context.Context, id, name string) ([]domain.Node, error)
	// Delete は中にあるものも消す。
	Delete(ctx context.Context, id string) ([]domain.Node, error)
	// Move は parentID の中の、beforeID の前へ動かす。beforeID が空なら末尾へ動かす。
	Move(ctx context.Context, id, parentID, beforeID string) ([]domain.Node, error)
	SetExpanded(ctx context.Context, id string, expanded bool) error
	Request(ctx context.Context, id string) (domain.Request, error)
	UpdateRequest(ctx context.Context, id string, req *domain.Request) ([]domain.Node, error)
}

// sidebar は、保存したフォルダーとリクエストのツリー。
type sidebar struct {
	screen *Screen
	nodes  Nodes
	tree   *ui.Signal[*tree]
	// selected はツリーで選んでいるもの。フォルダーのこともあるので、開いているリクエストとは限らない。
	selected *ui.Signal[string]
	expanded *ui.Set[string]
	// stored は、開いていると保存してあるフォルダー。
	stored   []string
	deleting *ui.Signal[bool]
	doomed   *ui.Signal[domain.Node] // 削除してよいか尋ねているもの
	list     *ui.TreeElement[domain.Node, string]
	area     ui.Element // ツリーと、その下の余白
	naming   string     // これから名前を入力するもの
	target   *ui.Signal[hover]
	// cancelExpand は、ドラッグ中に予約した、フォルダーを開く動きを取り消す。
	cancelExpand func()
}

func newSidebar(sc *Screen, nodes Nodes) *sidebar {
	return &sidebar{
		screen: sc, nodes: nodes, tree: ui.NewSignal(newTree(nil)), selected: ui.NewSignal(""), expanded: ui.NewSet[string](),
		target: ui.NewSignal(hover{}), cancelExpand: func() {},
		deleting: ui.NewSignal(false), doomed: ui.NewSignal(domain.Node{}),
	}
}

func (b *sidebar) view() {
	widgets.SidebarHeader("Requests", func() {
		widgets.IconButton(widgets.IconFolderPlus, "New Folder", func() { b.add("", true) })
		widgets.IconButton(widgets.IconPlus, "New Request", func() { b.add("", false) })
	})
	// 行のない所に落としたものは、最上位の末尾へ動かす。
	b.area = ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).
		OnDrop(func(d dragged, _ ui.Point) { b.drop(d.id, place{}) })
	b.area.Children(b.treeView)
	ui.AlertDialog(b.deleting, func() string {
		if b.doomed.Get().Folder {
			return "Delete folder?"
		}
		return "Delete request?"
	}, func() string {
		text := fmt.Sprintf("“%s” will be deleted.", b.doomed.Get().Name)
		if b.doomed.Get().Folder {
			text = fmt.Sprintf("“%s” and everything in it will be deleted.", b.doomed.Get().Name)
		}
		return text + " This cannot be undone."
	},
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Delete", Destructive: true, OnClick: func() {
			id := b.doomed.Peek().ID
			b.change("Failed to delete", func(ctx context.Context) ([]domain.Node, error) { return b.nodes.Delete(ctx, id) }, nil)
		}},
	)
	b.change("Failed to load the requests", b.nodes.List, func() {
		nodes := b.tree.Peek().byID
		for id := range nodes {
			if nodes[id].Expanded {
				b.stored = append(b.stored, id)
			}
		}
		slices.Sort(b.stored)
		b.expanded.Replace(b.stored...)
		b.screen.restore()
	})
	ui.Watch(func() string {
		keys := b.expanded.Keys()
		slices.Sort(keys)
		return strings.Join(keys, "\n")
	}, func(string, string) { b.storeExpanded() })
	ui.Watch(b.selected.Get, func(id, _ string) {
		if b.tree.Peek().isRequest(id) {
			b.screen.open(id)
		}
	})
}

func (b *sidebar) treeView() {
	ui.Show(func() bool { return len(b.tree.Get().byID) == 0 }, func() { ui.Text("No requests yet").Style(muted) })
	b.list = ui.Tree(
		func() []domain.Node { return b.tree.Get().kids[""] },
		func(n domain.Node) string { return n.ID },
		func(n domain.Node) []domain.Node { return b.tree.Get().kids[n.ID] },
		b.row,
	).RowHeight(rowHeight).Select(b.selected).Expanded(b.expanded).
		RowLabel(func(n domain.Node) string { return n.Name }).Label("Saved requests").
		OnActivate(b.activate).
		// 高さを中身に合わせると、ドラッグ中に開いたときに伸びず、下の行が隠れることがある。
		Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
	b.list.SelectionColor(s.Palette.SurfacePressed)
}

func (b *sidebar) row(n domain.Node, r ui.TreeRow) {
	if n.ID == b.naming {
		b.startNaming()
	}
	b.dragRow(n, r.Element())
	r.Element().ContextMenu(func(m *ui.Menu) {
		if n.Folder {
			m.Item("New Request").OnClick(func() { b.add(n.ID, false) })
			m.Item("New Folder").OnClick(func() { b.add(n.ID, true) })
			m.Separator()
		}
		m.Item("Rename").OnClick(func() { b.rename(n.ID) })
		m.Item("Delete...").OnClick(func() {
			b.doomed.Set(n)
			b.deleting.Set(true)
		})
	})
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(6), s.Align(s.Center), s.Dynamic(func() s.Attr {
		if b.target.Get() == (hover{n.ID, zoneInto}) {
			return dropInto
		}
		return s.Attr{}
	})).Children(func() {
		b.dropMarks(n)
		if n.Folder {
			ui.Icon(widgets.IconFolder).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		} else {
			method := n.Method
			if short, ok := methodNames[method]; ok {
				method = short
			}
			ui.Text(method).Style(s.FontSize(10), s.FontWeight(s.Bold), s.MinWidth(32), s.TextColor(methodColor(n.Method)))
		}
		name := ui.NewSignal(n.Name)
		// 開いているリクエストは、フォルダーを選んでいる間も見分けられるようにする。
		ui.EditableText(name).Style(widgets.OneLine, s.Dynamic(func() s.Attr {
			if b.screen.openID.Get() == n.ID {
				return s.FontWeight(s.Bold)
			}
			return s.Attr{}
		}))
		ui.Watch(name.Get, func(now, _ string) {
			if now == n.Name {
				return
			}
			if strings.TrimSpace(now) == "" {
				name.Set(n.Name)
				return
			}
			b.run("Failed to rename", func(ctx context.Context) ([]domain.Node, error) { return b.nodes.Rename(ctx, n.ID, now) }, func(err error) {
				if err != nil {
					name.Set(n.Name)
				}
			})
		})
	})
}

// activate はダブルクリックと Enter で呼ばれる。
func (b *sidebar) activate(n domain.Node) {
	if n.Folder {
		b.expanded.Toggle(n.ID)
		return
	}
	b.list.EditChosen()
}

// add は parentID の末尾に加え、続けて名前を入力させる。
func (b *sidebar) add(parentID string, folder bool) {
	name, title := "New Request", "Failed to add the request"
	r := domain.NewRequest()
	req := &r
	if folder {
		name, title, req = "New Folder", "Failed to add the folder", nil
	}
	var id string
	b.change(title, func(ctx context.Context) (nodes []domain.Node, err error) {
		id, nodes, err = b.nodes.Add(ctx, parentID, name, req)
		return nodes, err
	}, func() {
		if parentID != "" {
			b.expanded.Add(parentID)
		}
		b.rename(id)
	})
}

// rename は名前の入力を始める。
func (b *sidebar) rename(id string) {
	b.selected.Set(id)
	b.naming = id
	b.startNaming()
}

// reveal は、id の行が見えるまで送る。
func (b *sidebar) reveal(id string) {
	if i := slices.Index(b.tree.Peek().visible(b.expanded.PeekHas), id); i >= 0 {
		b.list.Reveal(i, 0, rowHeight)
	}
}

// startNaming は、naming の行があれば名前の入力を始める。まだなければ、行ができたときにもう一度呼ばれる。
func (b *sidebar) startNaming() {
	b.reveal(b.naming)
	b.screen.c.After(0, func() {
		if b.naming != "" && b.naming == b.selected.Peek() && b.list.EditChosen() {
			b.naming = ""
		}
	})
}

// storeExpanded は、開閉が変わったフォルダーを保存する。
func (b *sidebar) storeExpanded() {
	now := b.expanded.PeekKeys()
	for _, change := range []struct {
		from, to []string
		expanded bool
	}{{now, b.stored, true}, {b.stored, now, false}} {
		for _, id := range change.from {
			if slices.Contains(change.to, id) {
				continue
			}
			b.run("Failed to save the folder", func(ctx context.Context) ([]domain.Node, error) {
				return nil, b.nodes.SetExpanded(ctx, id, change.expanded)
			}, func(error) {})
		}
	}
	b.stored = now
}

// change は work を順に実行し、返った一覧を表示する。done は成功したときだけ呼ばれる。nil でもよい。
func (b *sidebar) change(title string, work func(ctx context.Context) ([]domain.Node, error), done func()) {
	b.run(title, work, func(err error) {
		if err == nil && done != nil {
			done()
		}
	})
}

// run は work を順に実行する。返った一覧が nil でなければ表示し、失敗は title で知らせる。
func (b *sidebar) run(title string, work func(ctx context.Context) ([]domain.Node, error), done func(err error)) {
	c := b.screen.c
	async.Run(c, b.screen.saver, func() ([]domain.Node, error) { return work(context.Background()) }, func(nodes []domain.Node, err error) {
		if err != nil {
			widgets.NotifyError(c, title, err)
		} else if nodes != nil {
			b.show(nodes)
		}
		done(err)
	})
}

// show は一覧を入れ替える。
func (b *sidebar) show(nodes []domain.Node) {
	b.tree.Set(newTree(nodes))
	if id := b.screen.openID.Peek(); id != "" && !b.tree.Peek().isRequest(id) {
		b.screen.closeRequest()
	}
}
