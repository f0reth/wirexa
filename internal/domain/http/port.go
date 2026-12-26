package httpdomain

import "context"

// Transport はリクエストを送る。ctx を取り消すと送信をやめる。
type Transport interface {
	Do(ctx context.Context, req Request) (Response, error)
}
