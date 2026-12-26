package mqttapp

import (
	"context"
	"slices"
	"sync"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
)

// disconnectQuiesce は切断の前に、送りかけのものを待つ時間 (ms)。
const disconnectQuiesce = 1000

// op はブローカーとの通信を伴う操作。1 つの接続で同時に動くのは 1 つだけ。
type op struct {
	// skip は始める直前に呼ばれ、true なら操作をやめる。nil なら必ず始める。
	skip func() bool
	// run は別の goroutine で動く。conn の状態に触れてはならない。
	run func() error
	// done は conn の goroutine で結果を受け取る。始める前に接続が閉じたら notFound を受け取る。
	done func(err error)
}

// conn は 1 本の接続。post で渡された処理は run の goroutine だけが順に動かすので、ロックは要らない。
type conn struct {
	events  domain.Events
	logger  cmn.Logger
	factory domain.BrokerClientFactory
	client  domain.BrokerClient
	ctx     context.Context
	cancel  context.CancelFunc
	// inbox は run の goroutine で動かす処理。run は通信を待たないので、送る側もすぐ進む。
	inbox chan func()
	// finished は run が終わると閉じる。
	finished chan struct{}
	config   domain.ConnectionConfig
	id       string
	scan     *scan // なければ nil。閉じ始めた接続では常に nil
	scanners sync.WaitGroup
	subs     []domain.Subscription // 購読した順
	queue    []op
	onClosed []func(error)
	state    domain.State
	busy     bool
	// silent は終了処理が始まり、もう通知しないことを表す。
	silent bool
}

func newConn(id string, config domain.ConnectionConfig, factory domain.BrokerClientFactory, events domain.Events, logger cmn.Logger) *conn {
	c := &conn{
		events: events, logger: logger, factory: factory, config: config, id: id,
		inbox: make(chan func()), finished: make(chan struct{}),
	}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.client = factory(config,
		func() { c.post(c.established) },
		func(err error) { c.post(func() { c.lost(err) }) },
	)
	return c
}

// post は fn を run の goroutine で動かす。接続がもう終わっていれば false を返し、fn は動かない。
func (c *conn) post(fn func()) bool {
	select {
	case c.inbox <- fn:
		return true
	case <-c.finished:
		return false
	}
}

func (c *conn) run() {
	c.enqueue(op{
		run: func() error { return c.client.Connect(c.ctx) },
		done: func(err error) {
			if err != nil {
				c.close(err)
			}
		},
	})
	c.changed(nil)
	for c.state != domain.StateClosed {
		(<-c.inbox)()
	}
	close(c.finished)
	c.scanners.Wait()
}

// changed は今の状態を知らせる。
func (c *conn) changed(cause error) {
	if cause != nil {
		c.logger.Error("MQTT connection error", "source", "mqtt", "connection_id", c.id, "error", cause)
	}
	if c.silent {
		return
	}
	c.events.ConnectionChanged(domain.ConnectionStatus{
		Cause: cause, ID: c.id, Subscriptions: slices.Clone(c.subs), State: c.state,
		Scanning: c.scan != nil && c.scan.running,
	})
}

// enqueue は操作を順番待ちに入れ、空いていれば始める。
func (c *conn) enqueue(o op) {
	c.queue = append(c.queue, o)
	c.next()
}

func (c *conn) next() {
	for !c.busy && len(c.queue) > 0 {
		o := c.queue[0]
		c.queue = c.queue[1:]
		if o.skip != nil && o.skip() {
			continue
		}
		c.busy = true
		go func() {
			err := o.run()
			c.post(func() {
				c.busy = false
				o.done(err)
				c.next()
			})
		}()
	}
}

// close は接続を閉じ始める。待っている操作はやめ、実行中の操作が終わってから切断する。
func (c *conn) close(cause error) {
	if c.state >= domain.StateClosing {
		return
	}
	c.state = domain.StateClosing
	c.cancel()
	c.stopScan(errScanStopped)
	waiting := c.queue
	c.queue = nil
	for _, o := range waiting {
		o.done(notFound(c.id))
	}
	if cause == nil {
		c.changed(nil)
	}
	c.enqueue(op{
		run: func() error { c.client.Disconnect(disconnectQuiesce); return nil },
		done: func(error) {
			c.state = domain.StateClosed
			c.logger.Info("MQTT disconnected", "source", "mqtt", "connection_id", c.id)
			c.changed(cause)
			for _, reply := range c.onClosed {
				reply(nil)
			}
		},
	})
}

// established は確立 (自動再接続を含む) のたびに呼ばれる。ブローカーは前の接続の購読を覚えていないので、張り直す。
func (c *conn) established() {
	if c.state >= domain.StateClosing {
		return
	}
	c.logger.Info("MQTT connected", "source", "mqtt", "connection_id", c.id)
	c.updateLink()
	c.changed(nil)
	for _, sub := range c.subs {
		c.resubscribe(sub.Topic)
	}
}

func (c *conn) lost(err error) {
	if c.state >= domain.StateClosing {
		return
	}
	c.updateLink()
	c.changed(err)
}

// updateLink は状態を実際の接続に合わせる。確立と切断の通知は別々の goroutine から来て順序が
// 入れ替わり得るので、どちらの通知かでは決めない。
func (c *conn) updateLink() {
	if c.client.IsConnected() {
		c.state = domain.StateConnected
	} else {
		c.state = domain.StateReconnecting
	}
}
