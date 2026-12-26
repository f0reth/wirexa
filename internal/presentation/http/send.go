package httpui

import (
	"context"
	"errors"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
	"github.com/f0reth/Wirexa/internal/presentation/async"
)

// result は送信の結果。err があれば失敗。
type result struct {
	err  error
	body *body
	res  domain.Response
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
	async.Run(sc.c, sc.runner, func() (*result, error) {
		defer cancel()
		res, err := sc.requests.Send(ctx, req)
		if err != nil {
			return &result{err: err}, nil
		}
		return &result{res: res, body: newBody(&res)}, nil
	}, func(r *result, _ error) {
		if sc.sending.Peek() != x { // 取り消した。
			discard(&r.res)
			return
		}
		sc.sending.Set(nil)
		sc.show(r)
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
