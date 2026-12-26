package udpui

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/udp"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

var (
	targetStyle   = s.Of(s.Width(s.Fill), s.Gap(4), s.Padding(6, 8), s.Align(s.Center))
	oneLine       = s.Of(s.Width(s.Fill), s.NoWrap(true))
	targetActions = s.Of(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
)

// Targets は保存した送信先を扱う。変更する操作は、変更した後の一覧を返す。
type Targets interface {
	List(ctx context.Context) ([]domain.Target, error)
	Save(ctx context.Context, target domain.Target) ([]domain.Target, error)
	Delete(ctx context.Context, id string) ([]domain.Target, error)
	Move(ctx context.Context, id, beforeID string) ([]domain.Target, error)
}

// targetForm は編集ダイアログの入力。id が空なら新しい送信先。
type targetForm struct {
	name, host, port *ui.Signal[string]
	saving           *ui.Signal[bool]
	id               string
}

// targetList は送信先の一覧と、その編集。
type targetList struct {
	c       *ui.Context
	targets Targets
	saver   async.Runner
	send    *sendForm
	tab     *ui.Signal[int]
	items   *ui.Signal[[]domain.Target]
	// selected は送信フォームに入れてある送信先の ID。フォームの宛先を書き換えると空になる。
	selected *ui.Signal[string]
	editing  *ui.Signal[*targetForm]
	deleting *ui.Signal[bool]
	doomed   *ui.Signal[domain.Target] // 削除してよいか尋ねている送信先
}

func newTargetList(targets Targets, saver async.Runner, send *sendForm, tab *ui.Signal[int]) *targetList {
	return &targetList{
		targets:  targets,
		saver:    saver,
		send:     send,
		tab:      tab,
		items:    ui.NewSignalFunc([]domain.Target(nil), nil),
		selected: ui.NewSignal(""),
		editing:  ui.NewSignal[*targetForm](nil),
		deleting: ui.NewSignal(false),
		doomed:   ui.NewSignal(domain.Target{}),
	}
}

func address(t domain.Target) string { return fmt.Sprintf("%s:%d", t.Host, t.Port) }

// title は一覧に出す名前。名前は省けるので、なければ宛先を使う。
func title(t domain.Target) string {
	if t.Name == "" {
		return address(t)
	}
	return t.Name
}

func (l *targetList) view() {
	l.c = ui.Current()
	widgets.SidebarHeader("Targets", func() {
		widgets.IconButton(widgets.IconPlus, "New Target", func() { l.edit(domain.Target{}) })
	})
	ui.List(l.items, func(t domain.Target) string { return t.ID }, l.row).
		Select(l.selected).SelectionColor(s.Palette.SurfacePressed).RowLabel(title).Label("Targets list").
		Reorder(l.move).
		Children(func() { ui.Text("No targets yet").Style(muted) }).
		Style(s.Width(s.Fill), s.Grow(1))

	ui.Watch(l.selected.Get, func(id, _ string) {
		if t, ok := l.find(id); ok {
			l.use(t)
		}
	})
	ui.Watch(func() string { return l.send.host.Get() + "\n" + l.send.port.Get() }, func(_, _ string) {
		t, ok := l.find(l.selected.Peek())
		if ok && (l.send.host.Peek() != t.Host || l.send.port.Peek() != strconv.Itoa(t.Port)) {
			l.selected.Set("")
		}
	})
	ui.DialogFor(l.editing, l.dialog)
	ui.AlertDialog(l.deleting, "Delete target?",
		func() string {
			return fmt.Sprintf("“%s” will be deleted. This cannot be undone.", title(l.doomed.Get()))
		},
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Delete", Destructive: true, OnClick: func() {
			id := l.doomed.Peek().ID
			l.change("Failed to delete target", func(ctx context.Context) ([]domain.Target, error) {
				return l.targets.Delete(ctx, id)
			}, nil)
		}},
	)
	l.change("Failed to load targets", l.targets.List, nil)
}

func (l *targetList) row(t domain.Target, r ui.ListRow) {
	r.Element().Group()
	ui.Row().Style(targetStyle).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(title(t)).Style(oneLine)
			if t.Name != "" {
				ui.Text(address(t)).Style(oneLine, muted, s.FontSize(12))
			}
		})
		ui.Row().Style(targetActions).Children(func() {
			widgets.IconButton(widgets.IconPencil, "Edit target "+title(t), func() { l.edit(t) })
			widgets.IconButton(widgets.IconTrash, "Delete target "+title(t), func() {
				l.doomed.Set(t)
				l.deleting.Set(true)
			})
		})
	})
}

func (l *targetList) find(id string) (domain.Target, bool) {
	items := l.items.Peek()
	i := slices.IndexFunc(items, func(t domain.Target) bool { return t.ID == id })
	if i < 0 {
		return domain.Target{}, false
	}
	return items[i], true
}

// use は t を送信フォームに入れる。
func (l *targetList) use(t domain.Target) {
	l.send.host.Set(t.Host)
	l.send.port.Set(strconv.Itoa(t.Port))
	l.tab.Set(sendTab)
}

// change は work を順に実行し、返った一覧を表示する。失敗は title で知らせる。done は nil でもよい。
func (l *targetList) change(title string, work func(ctx context.Context) ([]domain.Target, error), done func(err error)) {
	async.Run(l.c, l.saver, func() ([]domain.Target, error) { return work(context.Background()) },
		func(items []domain.Target, err error) {
			if err != nil {
				widgets.NotifyError(l.c, title, err)
			} else {
				l.items.Set(items)
			}
			if done != nil {
				done(err)
			}
		})
}

// move は rows の行を to の行の前へ動かす。選べるのは 1 行なので、rows も 1 つ。
func (l *targetList) move(rows []int, to int) {
	items := l.items.Peek()
	id, before := items[rows[0]].ID, ""
	if to < len(items) {
		before = items[to].ID
	}
	l.change("Failed to move target", func(ctx context.Context) ([]domain.Target, error) {
		return l.targets.Move(ctx, id, before)
	}, nil)
}

func (l *targetList) edit(t domain.Target) {
	port := ""
	if t.ID != "" {
		port = strconv.Itoa(t.Port)
	}
	l.editing.Set(&targetForm{
		id: t.ID, name: ui.NewSignal(t.Name), host: ui.NewSignal(t.Host), port: ui.NewSignal(port), saving: ui.NewSignal(false),
	})
}

func (l *targetList) dialog(f *targetForm, panel ui.Element) {
	heading := "New Target"
	if f.id != "" {
		heading = "Edit Target"
	}
	panel.Label(heading).Style(s.Width(360), s.Gap(12))
	save := func() { l.save(f) }
	ui.Text(heading).Style(s.FontWeight(s.Bold))
	input := func(name, placeholder string, value *ui.Signal[string]) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			label := ui.Text(name).Style(muted)
			ui.TextInput(value).Placeholder(placeholder).OnSubmit(save).LabelledBy(label).Style(s.Width(s.Fill))
		})
	}
	input("Name", "My Device", f.name)
	input("Host", "127.0.0.1", f.host)
	input("Port", "12345", f.port)
	ui.Row().Style(row, s.Justify(s.End)).Children(func() {
		ui.Button("Cancel").OnClick(func() { l.editing.Set(nil) })
		ui.PrimaryButton("Save").Disabled(f.saving).OnClick(save)
	})
}

// save は入力を保存する。失敗したら、直せるようダイアログを開いたままにする。
func (l *targetList) save(f *targetForm) {
	if f.saving.Peek() {
		return // Enter でも呼ばれるので、ボタンの無効化だけでは防げない。
	}
	f.saving.Set(true)
	t := domain.Target{ID: f.id, Name: f.name.Peek(), Host: f.host.Peek(), Port: number(f.port)}
	l.change("Failed to save target", func(ctx context.Context) ([]domain.Target, error) {
		return l.targets.Save(ctx, t)
	}, func(err error) {
		f.saving.Set(false)
		if err != nil {
			return
		}
		if l.editing.Peek() == f { // 待つ間に閉じて、別の送信先を開いているかもしれない。
			l.editing.Set(nil)
		}
		if t.ID != "" && l.selected.Peek() == t.ID {
			l.use(t)
		}
	})
}
