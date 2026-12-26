// Package presentation はネイティブ UI を提供する。
package presentation

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/f0reth/Wirexa/internal/presentation/async"
	mqttui "github.com/f0reth/Wirexa/internal/presentation/mqtt"
	udpui "github.com/f0reth/Wirexa/internal/presentation/udp"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

const (
	activityBarWidth    = 48
	activityIconSize    = 22
	defaultSidebarWidth = 240
)

var (
	fill          = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	activityBar   = s.Of(s.Width(activityBarWidth), s.Height(s.Fill), s.Gap(4), s.Padding(4), s.Background(s.Palette.Surface))
	activityStyle = s.Of(
		s.Width(s.Fill), s.Height(activityBarWidth-8), s.Padding(0), s.Radius(6),
		s.Align(s.Center), s.Justify(s.Center),
		s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		s.Checked(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Accent)),
	)
	sidebarStyle = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8), s.Padding(12))
	centered     = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center))
	muted        = s.Of(s.TextColor(s.Palette.TextMuted))
)

// besideBar は、バーのボタンの説明を隣のボタンに重ねずに右へ出す。
var besideBar = ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: 6}

// Theme は明暗の設定。
type Theme interface {
	// Apply は表示を切り替える。main スレッドで呼ばれる。
	Apply(dark bool)
	// Save は次の起動のために保存する。main スレッドの外で呼ばれる。
	Save(dark bool) error
}

// screen は 1 つのプロトコルの画面。
type screen struct {
	icon    *ui.SVG
	sidebar func()
	main    func()
	name    string
}

// Shell はウィンドウ全体の枠。プロトコルを切り替えるバー、サイドバー、本体を並べる。
type Shell struct {
	theme         Theme
	saver         async.Runner
	active        *ui.Signal[int]
	sidebarHidden *ui.Signal[bool]
	sidebarWidth  *ui.Signal[float32]
	screens       []screen
}

// NewShell は Shell を作る。saver は保存を、頼まれた順に実行する。
func NewShell(theme Theme, saver async.Runner, mqtt *mqttui.Screen, udp *udpui.Screen) *Shell {
	return &Shell{
		theme:         theme,
		saver:         saver,
		active:        ui.NewSignal(0),
		sidebarHidden: ui.NewSignal(false),
		sidebarWidth:  ui.NewSignal[float32](defaultSidebarWidth),
		screens: []screen{
			{name: "MQTT", icon: widgets.IconRadio, sidebar: mqtt.Sidebar, main: mqtt.Main},
			placeholder("HTTP", widgets.IconGlobe, "Requests"),
			{name: "UDP", icon: widgets.IconWifi, sidebar: udp.Sidebar, main: udp.Main},
		},
	}
}

// placeholder は、まだ作っていないプロトコルの画面。
func placeholder(name string, icon *ui.SVG, title string) screen {
	return screen{
		name: name,
		icon: icon,
		sidebar: func() {
			widgets.SidebarHeader(title, func() {})
		},
		main: func() {
			ui.Column().Style(centered).Children(func() {
				ui.Text(name + " is not available yet").Style(muted)
			})
		},
	}
}

// View はウィンドウの中身を作る。
func (sh *Shell) View() {
	ui.Row().Style(fill).Children(func() {
		sh.activityBar()
		ui.Split(sh.sidebarWidth,
			func() { sh.panels(sidebarStyle, func(sc screen) { sc.sidebar() }) },
			func() { sh.panels(fill, func(sc screen) { sc.main() }) },
		).Reset(defaultSidebarWidth).Collapsed(sh.sidebarHidden).Style(s.Grow(1), s.Height(s.Fill))
	})
}

func (sh *Shell) activityBar() {
	ui.Column().Style(activityBar).Children(func() {
		for i, sc := range sh.screens {
			ui.Button("").Label(sc.name).Tooltip(sc.name).TooltipPlacement(besideBar).Style(activityStyle).
				Checked(func() bool { return sh.active.Get() == i && !sh.sidebarHidden.Get() }).
				OnClick(func() { sh.choose(i) }).
				Children(func() { ui.Icon(sc.icon).Style(s.Width(activityIconSize), s.Height(activityIconSize)) })
		}
		ui.Spacer()
		sh.themeButton()
	})
}

// choose は i 番目の画面に切り替える。もう選んであれば、サイドバーを開け閉めする。
func (sh *Shell) choose(i int) {
	if sh.active.Peek() == i {
		sh.sidebarHidden.Set(!sh.sidebarHidden.Peek())
		return
	}
	sh.active.Set(i)
	sh.sidebarHidden.Set(false)
}

func (sh *Shell) themeButton() {
	c := ui.Current()
	label := func() string {
		if c.Theme().Dark {
			return "Switch to light mode"
		}
		return "Switch to dark mode"
	}
	ui.Button("").Label(label).Tooltip(label).TooltipPlacement(besideBar).Style(activityStyle).
		OnClick(func() { sh.setDark(c, !c.Theme().Dark) }).
		Children(func() {
			size := s.Of(s.Width(activityIconSize), s.Height(activityIconSize))
			ui.Show(func() bool { return c.Theme().Dark },
				func() { ui.Icon(widgets.IconSun).Style(size) },
				func() { ui.Icon(widgets.IconMoon).Style(size) })
		})
}

func (sh *Shell) setDark(c *ui.Context, dark bool) {
	sh.theme.Apply(dark)
	async.Run(c, sh.saver, func() (struct{}, error) { return struct{}{}, sh.theme.Save(dark) }, func(_ struct{}, err error) {
		if err != nil {
			widgets.NotifyError(c, "Failed to save the theme", err)
		}
	})
}

// panels は全部の画面を作り、選ばれていないものを隠す。作り直さないので、切り替えてもスクロールの位置などが残る。
func (sh *Shell) panels(style s.Attr, content func(sc screen)) {
	for i, sc := range sh.screens {
		ui.Column().Style(style).Hidden(func() bool { return sh.active.Get() != i }).Children(func() { content(sc) })
	}
}
