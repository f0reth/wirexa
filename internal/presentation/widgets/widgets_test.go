package widgets

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 長い文字が、右に並ぶ要素の上まで描かれない。
func TestOneLine_StaysInItsWidth(t *testing.T) {
	img := ui.Render(func() {
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			ui.Text(strings.Repeat("a/long/topic", 20)).Style(OneLine)
			ui.Row().Style(s.Width(100), s.Height(20))
		})
	}, 300, 20, 1)
	background := img.RGBAAt(299, 19)
	drawn := false
	for y := range 20 {
		for x := range 300 {
			if img.RGBAAt(x, y) == background {
				continue
			}
			drawn = true
			if x >= 200 {
				t.Fatalf("(%d, %d) に描かれた", x, y)
			}
		}
	}
	if !drawn {
		t.Error("文字が描かれていない")
	}
}

func TestShorten(t *testing.T) {
	for _, tt := range []struct {
		in, want string
		cut      bool
	}{{"abc", "abc", false}, {"abcd", "abc", true}, {"abあ", "ab", true}, {"あい", "あ", true}} {
		if got, cut := Shorten(tt.in, 3); got != tt.want || cut != tt.cut {
			t.Errorf("Shorten(%q) = %q %t", tt.in, got, cut)
		}
	}
}
