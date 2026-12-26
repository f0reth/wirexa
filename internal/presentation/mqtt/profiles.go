package mqttui

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/saved"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

// LastProfile は、最後に選んだプロファイルの ID を次の起動のために保存する。main スレッドの外で呼ばれる。
type LastProfile interface {
	Load() (string, error)
	Save(id string) error
}

// address はブローカーの宛先の入力。
type address struct{ scheme, host, port *ui.Signal[string] }

func newAddress(p *domain.Profile) address {
	return address{ui.NewSignal(p.Scheme), ui.NewSignal(p.Host), ui.NewSignal(strconv.Itoa(p.Port))}
}

// profile は p の宛先を入力に置き換えたものを返す。数字でないポートは 0 にして、検証で拒否させる。
func (a address) profile(p domain.Profile) domain.Profile {
	port, err := strconv.Atoi(strings.TrimSpace(a.port.Get()))
	if err != nil {
		port = 0
	}
	p.Scheme, p.Host, p.Port = a.scheme.Get(), a.host.Get(), port
	return p
}

// view は入力欄を作る。スキームを選び直すと、ポートはその既定になる。
func (a address) view(disabled func() bool, submit func()) {
	ui.Row().Style(s.Grow(1), s.MinWidth(300), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Select(a.scheme, domain.Schemes).Label("Broker scheme").Disabled(disabled).Style(s.Width(90))
		ui.TextInput(a.host).Placeholder("localhost").OnSubmit(submit).Label("Broker host").Disabled(disabled).
			Style(s.Grow(1), s.MinWidth(0))
		ui.TextInput(a.port).Placeholder("1883").OnSubmit(submit).Label("Broker port").Disabled(disabled).Style(s.Width(70))
	})
	ui.Watch(a.scheme.Get, func(scheme, prev string) {
		if prev != "" {
			a.port.Set(strconv.Itoa(domain.DefaultPort(scheme)))
		}
	})
}

// profileForm は編集ダイアログの入力。
type profileForm struct {
	original                           domain.Profile // ID が空なら新しいプロファイル
	address                            address
	name, clientID, username, password *ui.Signal[string]
	useTLS, saving                     *ui.Signal[bool]
}

// profileList はプロファイルの一覧と、その編集。
type profileList struct {
	*saved.List[domain.Profile]
	screen  *Screen
	last    LastProfile
	saver   async.Runner
	editing *ui.Signal[*profileForm]
	// edited は、ダイアログで保存するたびに増える。
	edited *ui.Signal[int]
	// stored は最後に保存した選択。
	stored string
}

func newProfileList(sc *Screen, profiles saved.Store[domain.Profile], last LastProfile, saver async.Runner) *profileList {
	l := &profileList{screen: sc, last: last, saver: saver, editing: ui.NewSignal[*profileForm](nil), edited: ui.NewSignal(0)}
	l.List = saved.New(saved.Kind[domain.Profile]{
		Noun:    "broker",
		ID:      func(p domain.Profile) string { return p.ID },
		Title:   func(p domain.Profile) string { return p.Name },
		Detail:  func(p domain.Profile) string { return p.Broker() },
		Leading: func(p domain.Profile) { stateDot(sc.session(p.ID)) },
		Edit:    l.edit,
		Deleted: func(p domain.Profile) { sc.forget(p.ID) },
	}, profiles, saver)
	return l
}

func (l *profileList) view() {
	c := ui.Current()
	widgets.SidebarHeader("Brokers", func() {
		widgets.IconButton(widgets.IconPlus, "New Broker", func() {
			l.edit(domain.Profile{Scheme: "mqtt", Host: "localhost", Port: domain.DefaultPort("mqtt")})
		})
	})
	l.View()
	ui.DialogFor(l.editing, l.dialog)
	// saver は順に実行するので、この結果は一覧の読み込みの後に届く。
	async.Run(c, l.saver, l.last.Load, func(id string, err error) {
		if err != nil {
			widgets.NotifyError(c, "Failed to restore the last broker", err)
			return
		}
		l.stored = id
		if _, ok := l.Find(id); ok && l.Selected.Peek() == "" {
			l.Selected.Set(id)
		}
	})
	ui.Watch(l.Selected.Get, func(id, _ string) {
		if id == l.stored {
			return
		}
		l.stored = id
		async.Run(c, l.saver, func() (struct{}, error) { return struct{}{}, l.last.Save(id) }, func(_ struct{}, err error) {
			if err != nil {
				widgets.NotifyError(c, "Failed to save the last broker", err)
			}
		})
	})
}

func (l *profileList) edit(p domain.Profile) {
	l.editing.Set(&profileForm{
		original: p, address: newAddress(&p),
		name: ui.NewSignal(p.Name), clientID: ui.NewSignal(p.ClientID),
		username: ui.NewSignal(p.Username), password: ui.NewSignal(p.Password),
		useTLS: ui.NewSignal(p.UseTLS), saving: ui.NewSignal(false),
	})
}

func (l *profileList) dialog(f *profileForm, panel ui.Element) {
	heading := "New Broker"
	live := func() bool { return false }
	if f.original.ID != "" {
		heading = "Edit Broker"
		live = l.screen.session(f.original.ID).live
	}
	panel.Label(heading).Style(s.Width(460), s.Gap(12))
	save := func() {
		if !live() {
			l.save(f, false)
		}
	}
	ui.Text(heading).Style(s.FontWeight(s.Bold))
	input := func(name, placeholder string, value *ui.Signal[string]) *ui.TextInputElement {
		var field *ui.TextInputElement
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			label := ui.Text(name).Style(muted)
			field = ui.TextInput(value).Placeholder(placeholder).OnSubmit(save)
			field.LabelledBy(label).Style(s.Width(s.Fill))
		})
		return field
	}
	input("Name", "My Broker", f.name)
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Text("Broker URL").Style(muted)
		ui.Row().Style(s.Width(s.Fill)).Children(func() { f.address.view(func() bool { return false }, save) })
	})
	input("Client ID", "(auto-generated if empty)", f.clientID)
	input("Username", "(optional)", f.username)
	input("Password", "(optional)", f.password).Password(true)
	ui.Checkbox(f.useTLS, "Use TLS")
	ui.Show(live, func() {
		ui.Text("This broker has an active connection. Use Save & Connect to apply changes.").Style(muted)
	})
	ui.Row().Style(row, s.Justify(s.End)).Children(func() {
		ui.Button("Cancel").OnClick(func() { l.editing.Set(nil) })
		ui.Button("Save & Connect").Disabled(f.saving).OnClick(func() { l.save(f, true) })
		ui.PrimaryButton("Save").Disabled(func() bool { return f.saving.Get() || live() }).OnClick(save)
	})
}

// save は入力を保存し、そのブローカーを選ぶ。失敗したら、直せるようダイアログを開いたままにする。
func (l *profileList) save(f *profileForm, connect bool) {
	if f.saving.Peek() {
		return // Enter でも呼ばれるので、ボタンの無効化だけでは防げない。
	}
	f.saving.Set(true)
	p := f.address.profile(f.original)
	p.Name, p.ClientID, p.Username, p.Password = f.name.Peek(), f.clientID.Peek(), f.username.Peek(), f.password.Peek()
	p.UseTLS = f.useTLS.Peek()
	l.Save(p, func(p domain.Profile, err error) {
		f.saving.Set(false)
		if err != nil {
			return
		}
		if l.editing.Peek() == f { // 待つ間に閉じて、別のブローカーを開いているかもしれない。
			l.editing.Set(nil)
		}
		l.edited.Set(l.edited.Peek() + 1)
		l.Selected.Set(p.ID)
		if connect {
			l.screen.session(p.ID).reconnect(p)
		}
	})
}
