// Package widgets は、プロトコルによらない UI の部品を提供する。
package widgets

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

// lucide は Lucide 0.577.0 のアイコン。ライセンスは lucide/LICENSE。
//
//go:embed lucide/*.svg
var lucide embed.FS

// アイコン。SVG の解析は 1 回で済むよう、ここで行う。
var (
	IconBell       = icon("bell")
	IconBellOff    = icon("bell-off")
	IconFolder     = icon("folder")
	IconFolderPlus = icon("folder-plus")
	IconGlobe      = icon("globe")
	IconMoon       = icon("moon")
	IconPanelRight = icon("panel-right")
	IconPencil     = icon("pencil")
	IconPlus       = icon("plus")
	IconRadio      = icon("radio")
	IconSun        = icon("sun")
	IconTrash      = icon("trash-2")
	IconWifi       = icon("wifi")
	IconX          = icon("x")
)

func icon(name string) *ui.SVG {
	data, err := lucide.ReadFile("lucide/" + name + ".svg")
	if err != nil {
		panic(err) // 埋め込みの名前の誤り。起動すれば必ず分かる
	}
	return ui.MustParseSVG(data)
}
