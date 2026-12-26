package mqttui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
)

var barStyle = s.Of(
	s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Padding(8, 12), s.Align(s.Center), s.Radius(8), s.Background(s.Palette.Surface),
)

func stateText(state domain.State) string {
	switch state {
	case domain.StateConnecting:
		return "Connecting…"
	case domain.StateConnected:
		return "Connected"
	case domain.StateReconnecting:
		return "Reconnecting…"
	case domain.StateClosing:
		return "Disconnecting…"
	default:
		return "Disconnected"
	}
}

// stateDot は接続の状態を色で示す。
func stateDot(x *session) {
	is := func(states ...domain.State) func() bool {
		return func() bool {
			for _, state := range states {
				if x.state.Get() == state {
					return true
				}
			}
			return false
		}
	}
	ui.Row().Label(func() string { return stateText(x.state.Get()) }).Style(
		s.Width(8), s.Height(8), s.Radius(4), s.Background(s.Palette.BorderStrong),
		s.When(is(domain.StateConnected), s.Background(s.Palette.Success)),
		s.When(is(domain.StateConnecting, domain.StateReconnecting, domain.StateClosing), s.Background(s.Palette.Warning)),
	)
}

// connectionBar は選んだブローカーの状態と宛先を出し、つなぐ・切るを受け付ける。
// 宛先は、つながっていない間だけ、ここでも変えられる。
func (sc *Screen) connectionBar(x *session, p domain.Profile) {
	a := newAddress(&p)
	edited := func() domain.Profile {
		current, ok := sc.profiles.Find(p.ID)
		if !ok {
			current = p
		}
		return a.profile(current)
	}
	connect := func() { x.connect(edited()) }
	ui.Row().Style(barStyle).Children(func() {
		stateDot(x)
		ui.Text(func() string { return stateText(x.state.Get()) }).Style(s.Width(110))
		a.view(x.live, connect)
		ui.Show(x.live, func() {
			ui.Button(func() string {
				if x.state.Get() == domain.StateConnecting {
					return "Cancel"
				}
				return "Disconnect"
			}).Disabled(func() bool { return x.state.Get() == domain.StateClosing }).OnClick(x.disconnect)
		}, func() {
			ui.PrimaryButton("Connect").OnClick(connect)
		})
	})
	// 打っている途中の誤った値は保存しない。つなぐときに理由を出す。
	type target struct{ scheme, host, port string }
	ui.Watch(func() target { return target{a.scheme.Get(), a.host.Get(), a.port.Get()} }, func(target, target) {
		current, ok := sc.profiles.Find(p.ID)
		if next := a.profile(current); ok && next != current && next.Validate() == nil {
			sc.profiles.Save(next, func(domain.Profile, error) {})
		}
	})
}
