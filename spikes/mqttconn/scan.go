package mqttconn

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

const scanQuiesce = 250

var errScanStopped = errors.New("topic scan was stopped")

// scan はトピックのスキャン 1 回分。元の接続とは別のクライアントで # を購読する。
// 同じ接続で購読すると、ほかの購読と重なってメッセージが重複する。
type scan struct {
	cancel  context.CancelFunc
	waiters []func(error)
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
	c.workers.Go(func() { c.runScan(ctx, sc) })
}

// runScan はスキャンの接続を、止められるまで受け持つ。client に触るのはこの goroutine だけ。
func (c *conn) runScan(ctx context.Context, sc *scan) {
	config := c.config
	config.ClientID = "wirexa-scan-" + uuid.NewString()[:8]
	client := c.factory(config, func() {}, func(err error) {
		c.post(func() { c.endScan(sc, wrap("keep the topic scan", err)) })
	})
	err := client.Connect(ctx)
	if err == nil {
		err = client.Subscribe("#", 0, func(topic string, _ []byte, _ byte, _ bool) { c.events.Topic(c.id, topic) })
	}
	if err != nil {
		c.post(func() { c.endScan(sc, wrap("start the topic scan", err)) })
	} else {
		c.post(func() { c.scanStarted(sc) })
	}
	<-ctx.Done()
	client.Disconnect(scanQuiesce)
}

func (c *conn) scanStarted(sc *scan) {
	if c.scan != sc {
		return
	}
	sc.running = true
	for _, reply := range sc.waiters {
		reply(nil)
	}
	sc.waiters = nil
	c.changed(nil)
}

// endScan は sc がまだ今のスキャンなら終える。
func (c *conn) endScan(sc *scan, cause error) {
	if c.scan == sc {
		c.stopScan(cause)
	}
}

// stopScan は今のスキャンを終える。開始を待っている呼び出しには cause を返す。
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
	if !sc.running || c.state >= Closing {
		return
	}
	if errors.Is(cause, errScanStopped) {
		cause = nil
	}
	c.changed(cause)
}
