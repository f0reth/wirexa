package presentation

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	httpdomain "github.com/f0reth/Wirexa/internal/domain/http"
	mqttdomain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	udpdomain "github.com/f0reth/Wirexa/internal/domain/udp"
	httpui "github.com/f0reth/Wirexa/internal/presentation/http"
	mqttui "github.com/f0reth/Wirexa/internal/presentation/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/saved"
	udpui "github.com/f0reth/Wirexa/internal/presentation/udp"
)

// fakeTheme は表示と保存の呼び出しを記録する。
type fakeTheme struct {
	tt    *ui.Tester
	err   error
	saved []bool
}

func (f *fakeTheme) Apply(dark bool) { f.tt.SetDark(dark) }

func (f *fakeTheme) Save(dark bool) error {
	f.saved = append(f.saved, dark)
	return f.err
}

// inline は渡された処理をその場で実行する。
type inline struct{}

func (inline) Do(job func()) { job() }

// empty は何も保存していない保存先。
type empty[T any] struct{ saved.Store[T] }

func (empty[T]) List(context.Context) ([]T, error) { return nil, nil }

type noProfile struct{ mqttui.LastProfile }

func (noProfile) Load() (string, error) { return "", nil }

type noNodes struct{ httpui.Nodes }

func (noNodes) List(context.Context) ([]httpdomain.Node, error) { return nil, nil }

func newTester(t *testing.T) (*ui.Tester, *fakeTheme) {
	t.Helper()
	theme := &fakeTheme{}
	udp := udpui.New(nil, func(udpdomain.Events) udpui.Listener { return nil }, empty[udpdomain.Target]{}, inline{}, inline{})
	mqtt := mqttui.New(func(mqttdomain.Events) mqttui.Connections { return nil }, mqttui.Stores{
		Profiles: empty[mqttdomain.Profile]{}, Last: noProfile{}, Presets: empty[mqttdomain.Preset]{},
	}, inline{}, inline{})
	tt := ui.NewTester(NewShell(theme, inline{}, mqtt, httpui.New(nil, nil, httpui.Stores{Nodes: noNodes{}, Last: noProfile{}}, inline{}, inline{}), udp).View, 1000, 700)
	theme.tt = tt
	t.Cleanup(func() {
		if u := tt.Untracked(); len(u) > 0 {
			t.Errorf("更新されない読み取り: %v", u)
		}
	})
	return tt, theme
}

// wantScreen は、name のボタンだけが押されていて、title のサイドバーと name の本体だけが見えることを確かめる。
func wantScreen(t *testing.T, tt *ui.Tester, name, title string) {
	t.Helper()
	for _, sc := range []struct{ name, title, main string }{
		{"MQTT", "Brokers", "Select a broker from the sidebar"}, {"HTTP", "Requests", "Send a request to see the response"}, {"UDP", "Targets", "Send Packet"},
	} {
		shown := sc.name == name
		if got := tt.Checked(sc.name); got != (shown && title != "") {
			t.Errorf("%s の Checked = %t", sc.name, got)
		}
		if got := tt.HasExactText(sc.title); got != (sc.title == title) {
			t.Errorf("サイドバー %s が見える = %t", sc.title, got)
		}
		if got := tt.HasText(sc.main); got != shown {
			t.Errorf("本体 %s が見える = %t", sc.name, got)
		}
	}
}

func TestShell_SwitchesProtocols(t *testing.T) {
	tt, _ := newTester(t)
	wantScreen(t, tt, "MQTT", "Brokers")
	tt.Click("HTTP")
	wantScreen(t, tt, "HTTP", "Requests")
	tt.Click("UDP")
	wantScreen(t, tt, "UDP", "Targets")
	tt.Click("MQTT")
	wantScreen(t, tt, "MQTT", "Brokers")
}

func TestShell_ActiveProtocolTogglesSidebar(t *testing.T) {
	tt, _ := newTester(t)
	tt.Click("HTTP")
	tt.Click("HTTP")
	wantScreen(t, tt, "HTTP", "") // 閉じても本体は HTTP のまま。
	tt.Click("HTTP")
	wantScreen(t, tt, "HTTP", "Requests")
	tt.Click("HTTP")
	tt.Click("UDP") // 別のプロトコルを選ぶと、閉じたサイドバーが開く。
	wantScreen(t, tt, "UDP", "Targets")
}

func TestShell_SwitchesWithKeyboard(t *testing.T) {
	tt, _ := newTester(t)
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("MQTT") {
		t.Fatal("最初の Tab で MQTT に移らない")
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyEnter)
	wantScreen(t, tt, "HTTP", "Requests")
}

// Tab だけで、見えている操作のすべてに移れる。タブなど一組のものには 1 度だけ止まり、中は矢印で移る。
func TestShell_TabReachesEverything(t *testing.T) {
	for _, name := range []string{"MQTT", "HTTP", "UDP"} {
		t.Run(name, func(t *testing.T) {
			tt, _ := newTester(t)
			if name != "MQTT" {
				tt.Click(name)
			}
			want := map[uint64]string{}
			for _, a := range tt.AccessAll() {
				grouped := a.Role == ui.RoleTab || a.Role == ui.RoleRadio || a.Segment || a.Selectable
				if a.Focusable && !a.Disabled && a.Role != ui.RoleText && (!grouped || a.Selected || a.Checked) {
					want[a.ID] = a.Name
				}
			}
			for range len(want) + 3 {
				tt.Key(0, ui.KeyTab)
				for _, a := range tt.AccessAll() {
					if a.Focused {
						delete(want, a.ID)
					}
				}
			}
			if len(want) > 0 {
				t.Errorf("Tab で届かない: %v", want)
			}
		})
	}
}

func TestShell_ArrowsSwitchTabs(t *testing.T) {
	tt, _ := newTester(t)
	tt.Click("HTTP")
	tt.Click("Params")
	tt.Key(0, ui.KeyRight)
	_, params := tt.AccessNamed("Add Parameter")
	_, headers := tt.AccessNamed("Add Header")
	if !tt.Focused("Headers") || params || !headers {
		t.Errorf("右の矢印で Headers に移らない: %q", tt.Texts())
	}
}

// 別のプロトコルへ移って戻っても、書きかけの内容は残る。
func TestShell_KeepsDrafts(t *testing.T) {
	tt, _ := newTester(t)
	tt.Click("HTTP")
	tt.Click("URL")
	tt.Type("https://example.com/draft")
	tt.Click("UDP")
	tt.Click("HTTP")
	if a, ok := tt.AccessNamed("URL"); !ok || a.Value != "https://example.com/draft" {
		t.Errorf("URL = %q", a.Value)
	}
}

func TestShell_Theme(t *testing.T) {
	tt, theme := newTester(t)
	tt.SetDark(false)
	tt.Click("Switch to dark mode")
	tt.Click("Switch to light mode") // 切り替わると、ボタンの名前も変わる。
	if len(theme.saved) != 2 || !theme.saved[0] || theme.saved[1] {
		t.Errorf("saved %v", theme.saved)
	}
}

func TestShell_ThemeSaveFailure(t *testing.T) {
	tt, theme := newTester(t)
	theme.err = errors.New("disk is full")
	tt.SetDark(false)
	tt.Click("Switch to dark mode")
	tt.Frame()
	if !tt.HasText("Failed to save the theme") || !tt.HasText("disk is full") {
		t.Errorf("失敗を知らせない: %q", tt.Texts())
	}
	tt.Advance(20 * time.Second)
	if tt.HasText("disk is full") {
		t.Error("通知が消えない")
	}
}
