package widgets

import (
	"encoding/hex"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// TimeFormat は受信した時刻の表示形式。
const TimeFormat = "15:04:05.000"

// Shorten は text を limit バイトまでにする。cut は途中までにしたかを表す。
func Shorten(text string, limit int) (short string, cut bool) {
	if len(text) <= limit {
		return text, false
	}
	for !utf8.RuneStart(text[limit]) { // 文字の途中では切らない。
		limit--
	}
	return text[:limit], true
}

// HexDump は data の先頭 limit バイトを、16 進と文字を並べた表にする。cut は途中までにしたかを表す。
func HexDump(data []byte, limit int) (dump string, cut bool) {
	shown := data[:min(len(data), limit)]
	return strings.TrimSuffix(hex.Dump(shown), "\n"), len(shown) < len(data)
}

// Copy は text をクリップボードに入れ、結果を知らせる。
func Copy(c *ui.Context, text string) {
	c.WriteClipboardThen(text, func(err error) {
		if err != nil {
			NotifyError(c, "Failed to copy", err)
			return
		}
		c.Toast("Copied")
	})
}
