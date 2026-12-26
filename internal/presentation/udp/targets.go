package udpui

import (
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/udp"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/saved"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

// targetForm は編集ダイアログの入力。id が空なら新しい送信先。
type targetForm struct {
	name, host, port *ui.Signal[string]
	saving           *ui.Signal[bool]
	id               string
}

// targetList は送信先の一覧と、その編集。送信フォームに入れてある送信先が選ばれていて、
// フォームの宛先を書き換えると選択が外れる。
type targetList struct {
	*saved.List[domain.Target]
	send    *sendForm
	tab     *ui.Signal[int]
	editing *ui.Signal[*targetForm]
}

func newTargetList(targets saved.Store[domain.Target], saver async.Runner, send *sendForm, tab *ui.Signal[int]) *targetList {
	l := &targetList{send: send, tab: tab, editing: ui.NewSignal[*targetForm](nil)}
	l.List = saved.New(saved.Kind[domain.Target]{
		Noun:  "target",
		ID:    func(t domain.Target) string { return t.ID },
		Title: title,
		Detail: func(t domain.Target) string {
			if t.Name == "" {
				return "" // 1 行目に宛先が出ている。
			}
			return address(t)
		},
		Edit: l.edit,
	}, targets, saver)
	return l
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
	widgets.SidebarHeader("Targets", func() {
		widgets.IconButton(widgets.IconPlus, "New Target", func() { l.edit(domain.Target{}) })
	})
	l.View()
	ui.Watch(l.Selected.Get, func(id, _ string) {
		if t, ok := l.Find(id); ok {
			l.use(t)
		}
	})
	ui.Watch(func() string { return l.send.host.Get() + "\n" + l.send.port.Get() }, func(_, _ string) {
		t, ok := l.Find(l.Selected.Peek())
		if ok && (l.send.host.Peek() != t.Host || l.send.port.Peek() != strconv.Itoa(t.Port)) {
			l.Selected.Set("")
		}
	})
	ui.DialogFor(l.editing, l.dialog)
}

// use は t を送信フォームに入れる。
func (l *targetList) use(t domain.Target) {
	l.send.host.Set(t.Host)
	l.send.port.Set(strconv.Itoa(t.Port))
	l.tab.Set(sendTab)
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
	l.Save(t, func(_ domain.Target, err error) {
		f.saving.Set(false)
		if err != nil {
			return
		}
		if l.editing.Peek() == f { // 待つ間に閉じて、別の送信先を開いているかもしれない。
			l.editing.Set(nil)
		}
		if t.ID != "" && l.Selected.Peek() == t.ID {
			l.use(t)
		}
	})
}
