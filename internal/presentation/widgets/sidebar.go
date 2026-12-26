package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// OneLine は残りの幅いっぱいの 1 行の文字。NoWrap だけでは、長い文字が右の要素に重なる。
var OneLine = s.Of(s.Width(s.Fill), s.Grow(1), s.MinWidth(0), s.MaxLines(1))

var (
	headerStyle     = s.Of(s.Width(s.Fill), s.Height(28), s.Align(s.Center))
	headingStyle    = s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.Grow(1))
	iconButtonStyle = s.Of(
		s.Width(26), s.Height(26), s.Padding(0), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
	)
)

// SidebarHeader はサイドバーの見出しと、その右に並べる操作を作る。
func SidebarHeader(title string, actions func()) {
	ui.Row().Style(headerStyle).Children(func() {
		ui.Text(title).Style(headingStyle)
		actions()
	})
}

// IconButton はアイコンだけのボタンを作る。label は説明と読み上げに使う。
func IconButton(icon *ui.SVG, label string, onClick func()) ui.Element {
	return ui.Button("").Label(label).Tooltip(label).Style(iconButtonStyle).OnClick(onClick).
		Children(func() { ui.Icon(icon).Style(s.Width(16), s.Height(16)) })
}
