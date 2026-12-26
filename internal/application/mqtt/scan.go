package mqttapp

import (
	"context"
	"uuid"
)

// scanQuiesce はスキャン用の接続を切る前に待つ時間 (ms)。
const scanQuiesce = 250

// Scan はブローカーに流れているトピックを、ctx が終わるか接続が閉じるまで TopicFound で知らせ続ける。
// それより前に続けられなくなったときだけエラーを返す。
//
// 元の接続とは別のクライアントで # を購読する。同じ接続で購読すると、ほかの購読と重なってメッセージが重複する。
func (s *Connections) Scan(ctx context.Context, id string) error {
	return s.call(id, func(c *conn, reply func(error)) {
		c.scanners.Go(func() { reply(c.scan(ctx)) })
	})
}

// scan は run とは別の goroutine で動く。conn の状態に触れてはならない。
func (c *conn) scan(stop context.Context) error {
	ctx, cancel := context.WithCancelCause(c.ctx)
	defer context.AfterFunc(stop, func() { cancel(nil) })()
	config := c.config
	// 同じクライアント ID でつなぐと、ブローカーが元の接続を切る。
	config.ClientID = "wirexa-scan-" + uuid.New().String()[:8]
	client := c.factory(config, func() {}, func(err error) { cancel(wrap("topic scan stopped", err)) })
	defer client.Disconnect(scanQuiesce)
	err := client.Connect(ctx)
	if err == nil {
		err = client.Subscribe("#", 0, func(topic string, _ []byte, _ byte, _ bool) { c.events.TopicFound(c.id, topic) })
	}
	if err != nil {
		cancel(wrap("failed to start the topic scan", err))
	}
	<-ctx.Done()
	if stop.Err() != nil || c.ctx.Err() != nil {
		return nil
	}
	return context.Cause(ctx)
}
