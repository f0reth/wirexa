package httpui

import (
	"context"
	"errors"
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
	"github.com/f0reth/Wirexa/internal/presentation/async"
)

// result は送信の結果。err があれば失敗。
type result struct {
	err error
	res domain.Response
}

// sending は送っている途中の送信。
type sending struct{ cancel context.CancelFunc }

// send は今の内容を送る。送っている途中なら何もしない。
func (sc *Screen) send() {
	if sc.sending.Peek() != nil {
		return // Enter でも呼ばれるので、ボタンの切り替えだけでは防げない。
	}
	sc.show(nil)
	sc.responseHidden.Set(false)
	ctx, cancel := context.WithCancel(context.Background())
	x := &sending{cancel: cancel}
	sc.sending.Set(x)
	req := sc.draft.request()
	async.Run(sc.c, sc.runner, func() (domain.Response, error) {
		defer cancel()
		return sc.sender.Send(ctx, req)
	}, func(res domain.Response, err error) {
		if sc.sending.Peek() != x { // 取り消した。
			discard(&res)
			return
		}
		sc.sending.Set(nil)
		sc.show(&result{res: res, err: err})
	})
}

// cancel は送信をやめる。応答を待たずに、次を送れるようにする。
func (sc *Screen) cancel() {
	if x := sc.sending.Peek(); x != nil {
		x.cancel()
		sc.sending.Set(nil)
		sc.show(&result{err: errCanceled})
	}
}

var errCanceled = errors.New("the request was canceled")

// show は結果を入れ替える。前のレスポンスの一時ファイルは要らなくなる。
func (sc *Screen) show(r *result) {
	if old := sc.result.Peek(); old != nil {
		discard(&old.res)
	}
	sc.result.Set(r)
}

func discard(res *domain.Response) {
	if res.Stored != nil {
		res.Stored.Discard()
	}
}

// responseView は最後の送信の結果を出す。
func (sc *Screen) responseView() {
	type state struct {
		result  *result
		sending bool
	}
	ui.Column().Style(panel, s.PaddingLeft(12)).Children(func() {
		ui.DynamicOn(func() state { return state{sc.result.Get(), sc.sending.Get() != nil} }, func(now state) {
			switch {
			case now.sending:
				ui.Text("Sending...").Style(muted)
			case now.result == nil:
				ui.Text("Send a request to see the response").Style(muted)
			case now.result.err != nil:
				ui.Text(now.result.err.Error()).Selectable().Style(s.TextColor(s.Palette.Danger), s.Width(s.Fill))
			default:
				statusView(&now.result.res)
			}
		})
	})
}

// statusView は、状態、大きさ、かかった時間を 1 行に並べる。
func statusView(res *domain.Response) {
	ui.Row().Style(line).Children(func() {
		ui.Text(res.Status).Style(s.FontWeight(s.Bold), s.TextColor(statusColor(res.StatusCode)))
		ui.Text(sizeText(res.Size)).Style(muted)
		ui.Text(fmt.Sprintf("%d ms", res.Elapsed.Round(time.Millisecond).Milliseconds())).Style(muted)
	})
}

func statusColor(code int) s.Color {
	switch {
	case code >= 400:
		return s.Palette.Danger
	case code >= 200 && code < 300:
		return s.Palette.Success
	default:
		return s.Palette.Text
	}
}

func sizeText(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
}
