package mqttui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/f0reth/Wirexa/internal/application/serial"
	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/uitest"
)

// fakeProfiles はプロファイルと最後の選択をメモリに持つ。検証は本物と同じ規則で行う。
type fakeProfiles struct {
	err   error
	last  string
	saves int // 最後の選択を保存した回数
	items []domain.Profile
}

func (f *fakeProfiles) List(context.Context) ([]domain.Profile, error) {
	return slices.Clone(f.items), f.err
}

func (f *fakeProfiles) Save(ctx context.Context, p domain.Profile) ([]domain.Profile, error) {
	if err := errors.Join(f.err, p.Validate()); err != nil {
		return nil, err
	}
	if i := slices.IndexFunc(f.items, func(o domain.Profile) bool { return o.ID == p.ID }); i >= 0 {
		f.items[i] = p
	} else {
		p.ID = fmt.Sprintf("new-%d", len(f.items))
		f.items = append(f.items, p)
	}
	return f.List(ctx)
}

func (f *fakeProfiles) Delete(ctx context.Context, id string) ([]domain.Profile, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.items = slices.DeleteFunc(f.items, func(o domain.Profile) bool { return o.ID == id })
	return f.List(ctx)
}

func (f *fakeProfiles) Move(ctx context.Context, _, _ string) ([]domain.Profile, error) {
	return f.List(ctx)
}

type fakeLast struct{ *fakeProfiles }

func (f fakeLast) Load() (string, error) { return f.last, f.err }

func (f fakeLast) Save(id string) error {
	f.last = id
	f.saves++
	return f.err
}

// screenTest は画面全体を操作する。
type screenTest struct {
	*uitest.Tester
	sc       *Screen
	conns    *fakeConns
	profiles *fakeProfiles
	presets  *fakePresets
}

func runScreen(t *testing.T, profiles *fakeProfiles, test func(x *screenTest)) {
	t.Helper()
	uitest.Run(t, func(*testing.T) (sidebar, main func(), body func(x *uitest.Tester)) {
		conns, presets := &fakeConns{scans: make(chan error)}, &fakePresets{}
		sc := New(func(events domain.Events) Connections { conns.events = events; return conns },
			Stores{profiles, fakeLast{profiles}, presets}, async.Go{}, &serial.Queue{})
		return sc.Sidebar, sc.Main, func(x *uitest.Tester) {
			test(&screenTest{x, sc, conns, profiles, presets})
			for _, s := range sc.sessions {
				s.stopScan()
			}
		}
	})
}

// status は、最後に始めた接続の状態を知らせる。
func (x *screenTest) status(state domain.State, cause error, topics ...string) {
	x.conns.events.ConnectionChanged(domain.ConnectionStatus{
		ID: fmt.Sprint("conn", x.conns.dialed), State: state, Cause: cause, Subscriptions: subs(topics...),
	})
	time.Sleep(async.Interval)
	x.Settle()
}

func (x *screenTest) wantCalls(want ...string) {
	x.T.Helper()
	x.Settle()
	if !slices.Equal(x.conns.calls, want) {
		x.T.Errorf("calls %q, want %q", x.conns.calls, want)
	}
	x.conns.calls = nil
}

func (x *screenTest) wantItems(want ...domain.Profile) {
	x.T.Helper()
	x.Settle()
	if !reflect.DeepEqual(x.profiles.items, want) {
		x.T.Errorf("保存 %+v\nwant %+v", x.profiles.items, want)
	}
}

func (x *screenTest) wantDisabled(name string, want bool) {
	x.T.Helper()
	if got := x.Access(name).Disabled; got != want {
		x.T.Errorf("%s の Disabled = %t", name, got)
	}
}

var (
	alpha = domain.Profile{ID: "a", Name: "Alpha", Scheme: "tcp", Host: "alpha.local", Port: 1883}
	beta  = domain.Profile{
		ID: "b", Name: "Beta", Scheme: "wss", Host: "beta.local", Port: 8884,
		ClientID: "me", Username: "alice", Password: "secret", UseTLS: true,
	}
)

func twoProfiles() *fakeProfiles { return &fakeProfiles{items: []domain.Profile{alpha, beta}} }

func TestProfiles_CreateAndConnect(t *testing.T) {
	runScreen(t, &fakeProfiles{items: []domain.Profile{alpha}}, func(x *screenTest) {
		x.Click("New Broker")
		x.WantValue("Broker scheme", "mqtt")
		x.WantValue("Broker host", "localhost")
		x.WantValue("Broker port", "1883")
		x.Click("Save & Connect")
		x.Want("Failed to save broker", "invalid name: is required")
		x.WantDialog("Save & Connect", true)
		x.Fill("Name", "Beta")
		x.Choose("Broker scheme", "wss") // ポートも変わる。
		x.Fill("Broker host", "beta.local")
		x.Fill("Client ID", "me")
		x.Fill("Username", "alice")
		x.Fill("Password", "secret")
		x.Click("Use TLS")
		x.Click("Save & Connect")
		x.WantDialog("Save & Connect", false)
		want := beta
		want.ID = "new-1"
		x.wantItems(alpha, want)
		x.wantCalls("connect wss://beta.local:8884 []")
		x.Want("Beta", "wss://beta.local:8884", "Connecting…")
	})
}

func TestProfiles_InvalidAddressIsNotSaved(t *testing.T) {
	runScreen(t, &fakeProfiles{}, func(x *screenTest) {
		x.Want("No brokers yet", "Select a broker from the sidebar")
		x.Click("New Broker")
		x.Fill("Name", "Bad")
		for _, tt := range []struct{ field, value, problem string }{
			{"Broker port", "0", "invalid port"},
			{"Broker port", "x", "invalid port"},
			{"Broker port", "65536", "invalid port"},
			{"Broker port", "1", ""},
			{"Broker host", "", "invalid host"},
			{"Broker host", "a b", "invalid host"},
		} {
			x.Fill(tt.field, tt.value)
			if tt.problem != "" {
				x.Click("Save")
				x.Want(tt.problem)
				x.WantDialog("Save", true)
			}
		}
		x.wantItems()
		x.Click("Cancel")
		x.WantDialog("Save", false)
	})
}

func TestProfiles_Edit(t *testing.T) {
	runScreen(t, twoProfiles(), func(x *screenTest) {
		x.Click("Alpha")
		x.WantValue("Broker host", "alpha.local")
		x.Click("Edit broker Beta")
		for name, value := range map[string]string{"Name": "Beta", "Client ID": "me", "Username": "alice"} {
			x.WantValue(name, value)
		}
		if x.HasText("secret") {
			t.Error("パスワードが見える")
		}
		x.Fill("Username", "bob")
		x.Click("Save")
		x.WantDialog("Save", false)
		edited := beta
		edited.Username = "bob"
		x.wantItems(alpha, edited) // 触っていない欄は変わらない。
		// 保存したブローカーが選ばれ、宛先の欄も変わる。
		x.WantValue("Broker host", "beta.local")
		x.Click("Edit broker Beta")
		x.Fill("Name", "Renamed")
		x.Click("Cancel")
		x.WantDialog("Cancel", false)
		x.wantItems(alpha, edited)
	})
}

// 選んでいるブローカーをダイアログで変えたら、接続バーも変わる。
func TestProfiles_SelectByKeyboard(t *testing.T) {
	runScreen(t, twoProfiles(), func(x *screenTest) {
		if err := x.Focus("Saved brokers"); err != nil {
			t.Fatal(err)
		}
		x.Key(0, ui.KeyDown)
		x.Settle()
		x.Want("Connect")
		x.WantNot("Select a broker from the sidebar")
	})
}

func TestProfiles_EditSelectedRefreshesBar(t *testing.T) {
	runScreen(t, twoProfiles(), func(x *screenTest) {
		x.Click("Alpha")
		x.Click("Edit broker Alpha")
		x.sc.profiles.editing.Peek().address.host.Set("renamed.local") // 同じ名前の欄が接続バーにもある。
		x.Click("Save")
		x.WantDialog("Save", false)
		x.WantValue("Broker host", "renamed.local")
		x.Want("tcp://renamed.local:1883")
	})
}

func TestBar_EditsAddressAndConnects(t *testing.T) {
	runScreen(t, twoProfiles(), func(x *screenTest) {
		x.Click("Alpha")
		x.wantItems(alpha, beta) // 開いただけでは保存しない。
		x.Choose("Broker scheme", "mqtts")
		x.WantValue("Broker port", "8883")
		x.Fill("Broker host", "new.local")
		x.Want("mqtts://new.local:8883")
		saved := alpha
		saved.Scheme, saved.Host, saved.Port = "mqtts", "new.local", 8883
		x.wantItems(saved, beta)

		x.Fill("Broker port", "0") // 誤った値は保存も接続もしないが、入力は残す。
		x.Click("Connect")
		x.Want("Failed to connect to Alpha", "invalid port")
		x.WantValue("Broker port", "0")
		x.WantNot("Failed to save broker") // 打っている途中には知らせない。
		x.wantCalls()
		x.Fill("Broker port", "1884")
		x.Click("Connect")
		x.wantCalls("connect mqtts://new.local:1884 []")
		x.wantDisabled("Broker host", true)
		x.Click("Cancel")
		x.wantCalls("disconnect conn1")
		x.status(domain.StateClosed, nil)
		x.wantDisabled("Broker host", false)
	})
}

// 接続が残っている間は、つながっていない宛先を保存させない。Save & Connect は閉じ終わってからつなぐ。
func TestProfiles_EditWhileLive(t *testing.T) {
	const notice = "This broker has an active connection"
	runScreen(t, twoProfiles(), func(x *screenTest) {
		x.Click("Alpha")
		x.Click("Connect")
		for _, state := range []domain.State{domain.StateConnecting, domain.StateConnected, domain.StateReconnecting} {
			x.status(state, nil, "kept")
			x.Click("Edit broker Alpha")
			x.Want(notice)
			x.wantDisabled("Save", true)
			x.Click("Name")
			x.Key(0, ui.KeyEnter)
			x.WantDialog("Save", true)
			x.Click("Name")
			x.Key(0, ui.KeyEscape)
			x.WantDialog("Save", false)
		}
		x.Click("Edit broker Beta") // 別のブローカーは変えられる。
		x.WantNot(notice)
		x.wantDisabled("Save", false)
		x.Key(0, ui.KeyEscape)
		x.WantDialog("Save", false)
		x.conns.calls = nil

		x.Click("Edit broker Alpha")
		x.Fill("Name", "Alpha 2")
		x.Click("Save & Connect")
		x.WantDialog("Save", false)
		x.wantCalls("disconnect conn1")
		x.status(domain.StateClosed, nil, "kept")
		x.wantCalls("connect tcp://alpha.local:1883 [{kept 0}]")
		x.status(domain.StateConnected, nil, "kept")
		x.status(domain.StateClosed, errNetwork)
		x.wantCalls() // つなぎ直すのは 1 回だけ。
		x.Want("Alpha 2", "Disconnected")
	})
}

func TestProfiles_DeleteDisconnects(t *testing.T) {
	runScreen(t, twoProfiles(), func(x *screenTest) {
		x.Click("Alpha")
		x.Click("Connect")
		x.status(domain.StateConnected, nil)
		x.profiles.err = errors.New("disk is full")
		x.Click("Delete broker Alpha")
		x.Click("Delete")
		x.WantDialog("Cancel", false)
		x.Want("Failed to delete broker", "Connected") // 消せなければ、接続も切らない。
		x.profiles.err = nil
		x.Click("Delete broker Alpha")
		x.Want("“Alpha” will be deleted")
		x.Click("Delete")
		x.WantDialog("Cancel", false)
		x.wantItems(beta)
		x.wantCalls("connect tcp://alpha.local:1883 []", "disconnect conn1")
		x.WantNot("Alpha")
		x.Want("Select a broker from the sidebar")
		x.status(domain.StateClosed, errNetwork) // 消したブローカーのことは知らせない。
		x.WantNot("network down")
		if x.profiles.last != "" {
			t.Errorf("last %q", x.profiles.last)
		}
	})
}

func TestProfiles_RestoresLast(t *testing.T) {
	profiles := twoProfiles()
	profiles.last = "b"
	runScreen(t, profiles, func(x *screenTest) {
		x.WantValue("Broker host", "beta.local")
		x.wantCalls() // 選ぶだけで、つながない。
		if profiles.saves != 0 {
			t.Error("起動しただけで保存した")
		}
		x.Click("Alpha")
		x.Settle()
		if profiles.last != "a" {
			t.Errorf("last %q", profiles.last)
		}
	})
	profiles.last = "deleted"
	runScreen(t, profiles, func(x *screenTest) { x.Want("Select a broker from the sidebar") })
	profiles.err = errors.New("database is locked")
	runScreen(t, profiles, func(x *screenTest) { x.Want("Failed to load brokers", "Failed to restore the last broker") })
}
