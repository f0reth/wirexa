package widgets

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// errorTimeout は失敗の通知を出しておく時間。読む前に消えないよう、既定の 4 秒より長くする。
const errorTimeout = 8 * time.Second

// NotifyError は操作の失敗を知らせる。同じ title の通知が出ていれば、増やさずに置き換える。
func NotifyError(c *ui.Context, title string, err error) {
	c.AddToast(ui.Toast{ID: title, Type: "error", Title: title, Description: err.Error(), Timeout: errorTimeout})
}
