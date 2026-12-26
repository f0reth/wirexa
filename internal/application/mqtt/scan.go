package mqttapp

import (
	"context"
	"errors"
	"uuid"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
)

// scanQuiesce はスキャン用の接続を切る前に待つ時間 (ms)。
const scanQuiesce = 250

// errScanStopped は、始まる前に止められたスキャンの開始が返す。
var errScanStopped = errors.New("topic scan was stopped")

// scan はトピックのスキャン 1 回分。元の接続とは別のクライアントで # を購読する。
// 同じ接続で購読すると、ほかの購読と重なってメッセージが重複する。
type scan struct {
	cancel  context.CancelFunc
	waiters []func(error) // 始まるのを待っている呼び出し
	running bool
}

func (c *conn) startScan(reply func(error)) {
	if c.scan != nil {
		if c.scan.running {
			reply(nil)
		} else {
			c.scan.waiters = append(c.scan.waiters, reply)
		}
		return
	}
	ctx, cancel := context.WithCancel(c.ctx)
	sc := &scan{cancel: cancel, waiters: []func(error){reply}}
	c.scan = sc
	c.scanners.Go(func() { c.runScan(ctx, sc) })
}

// runScan はスキャンの接続を、止められるまで受け持つ。client に触るのはこの goroutine だけ。
func (c *conn) runScan(ctx context.Context, sc *scan) {
	config := c.config
	// 同じクライアント ID でつなぐと、ブローカーが元の接続を切る。
	config.ClientID = "wirexa-scan-" + uuid.New().String()[:8]
	client := c.factory(config, func() {}, func(err error) {
		c.post(func() { c.endScan(sc, wrap("topic scan stopped", err)) })
	})
	err := client.Connect(ctx)
	if err == nil {
		err = client.Subscribe("#", 0, func(topic string, _ []byte, _ byte, _ bool) { c.events.TopicFound(c.id, topic) })
	}
	if err != nil {
		c.post(func() { c.endScan(sc, wrap("failed to start the topic scan", err)) })
	} else {
		c.post(func() { c.scanStarted(sc) })
	}
	<-ctx.Done()
	client.Disconnect(scanQuiesce)
}

func (c *conn) scanStarted(sc *scan) {
	if c.scan != sc {
		return // 始まる前に止められた。
	}
	sc.running = true
	c.changed(nil)
	for _, reply := range sc.waiters {
		reply(nil)
	}
	sc.waiters = nil
}

// endScan は、sc がまだ今のスキャンなら終える。
func (c *conn) endScan(sc *scan, cause error) {
	if c.scan == sc {
		c.stopScan(cause)
	}
}

// stopScan は今のスキャンを終える。始まるのを待っている呼び出しには cause を返す。
func (c *conn) stopScan(cause error) {
	sc := c.scan
	if sc == nil {
		return
	}
	c.scan = nil
	sc.cancel()
	for _, reply := range sc.waiters {
		reply(cause)
	}
	if !sc.running || c.state >= domain.StateClosing {
		return
	}
	if errors.Is(cause, errScanStopped) {
		cause = nil // 頼まれて止めた。
	}
	c.changed(cause)
}
