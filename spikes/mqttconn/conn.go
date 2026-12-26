package mqttconn

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
)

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

// conn は 1 本の接続。inbox と done 以外は run の goroutine だけが触るので、ロックは要らない。
type conn struct {
	events  Events
	factory domain.BrokerClientFactory
	client  domain.BrokerClient
	ctx     context.Context
	cancel  context.CancelFunc
	// inbox は run の goroutine で動かす処理。run は通信を待たないので、送る側もすぐ進む。
	inbox chan func()
	// done は run が終わると閉じる。
	done     chan struct{}
	scan     *scan
	id       string
	config   domain.ConnectionConfig
	subs     []domain.SubscriptionInfo
	queue    []op
	onClosed []func(error)
	workers  sync.WaitGroup
	state    State
	busy     bool
	// silent は終了処理が始まり、もう通知しないことを表す。
	silent bool
}

func newConn(id string, config domain.ConnectionConfig, events Events, factory domain.BrokerClientFactory) *conn {
	c := &conn{
		events: events, factory: factory, id: id, config: config,
		inbox: make(chan func()), done: make(chan struct{}),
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
	case <-c.done:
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
	for c.state != Closed {
		(<-c.inbox)()
	}
	close(c.done)
	c.workers.Wait()
}

// changed は今の状態を通知する。
func (c *conn) changed(cause error) {
	if c.silent {
		return
	}
	c.events.Changed(Status{
		Cause: cause, ID: c.id, ProfileID: c.config.ProfileID,
		Subscriptions: slices.Clone(c.subs), State: c.state,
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
		c.workers.Go(func() {
			err := o.run()
			c.post(func() {
				c.busy = false
				o.done(err)
				c.next()
			})
		})
	}
}

// close は接続を閉じ始める。待っている操作はやめ、実行中の操作が終わってから切断する。
func (c *conn) close(cause error) {
	if c.state >= Closing {
		return
	}
	c.state = Closing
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
			c.state = Closed
			c.changed(cause)
			for _, reply := range c.onClosed {
				reply(nil)
			}
		},
	})
}

// established は確立 (自動再接続を含む) のたびに呼ばれ、購読を張り直す。
func (c *conn) established() {
	if c.state >= Closing {
		return
	}
	c.updateLink()
	c.changed(nil)
	for _, sub := range c.subs {
		c.resubscribe(sub.Topic)
	}
}

func (c *conn) lost(err error) {
	if c.state >= Closing {
		return
	}
	c.updateLink()
	c.changed(err)
}

// updateLink は状態を実際の接続に合わせる。確立と切断の通知は別々の goroutine から来て順序が
// 入れ替わり得るので、どちらの通知かでは決めない。
func (c *conn) updateLink() {
	if c.client.IsConnected() {
		c.state = Connected
	} else {
		c.state = Reconnecting
	}
}

func (c *conn) publish(topic, payload string, qos byte, retain bool, reply func(error)) {
	c.enqueue(op{
		run:  func() error { return wrap("publish", c.client.Publish(topic, qos, retain, payload)) },
		done: reply,
	})
}

func (c *conn) subscribe(topic string, qos byte, reply func(error)) {
	if c.state == Connecting {
		c.setSub(topic, qos)
		reply(nil)
		return
	}
	c.enqueue(op{
		run: func() error { return wrap("subscribe", c.client.Subscribe(topic, qos, c.receive)) },
		done: func(err error) {
			if err == nil {
				c.setSub(topic, qos)
			}
			reply(err)
		},
	})
}

func (c *conn) unsubscribe(topic string, reply func(error)) {
	if c.state == Connecting {
		c.deleteSub(topic, nil)
		reply(nil)
		return
	}
	c.enqueue(op{
		run: func() error { return wrap("unsubscribe", c.client.Unsubscribe(topic)) },
		done: func(err error) {
			// 応答がなくても、client は振り分け先を外している。残すと、購読中なのに届かない表示になる。
			if err == nil || errors.Is(err, domain.ErrAckTimeout) {
				c.deleteSub(topic, nil)
			}
			reply(err)
		},
	})
}

// resubscribe は topic を張り直す。始めるときの QoS を使い、その前に解除されていれば何もしない。
func (c *conn) resubscribe(topic string) {
	var qos byte
	var gone bool
	c.enqueue(op{
		skip: func() bool {
			i := c.subIndex(topic)
			if i >= 0 {
				qos = c.subs[i].QoS
			}
			return i < 0
		},
		run: func() error {
			err := c.client.Subscribe(topic, qos, c.receive)
			// 接続が切れて失敗したものは、次の再接続で張り直すので残す。
			gone = err != nil && (errors.Is(err, domain.ErrSubscriptionRejected) || c.client.IsConnected())
			if gone {
				_ = c.client.Unsubscribe(topic) //nolint:errcheck // client に残った振り分け先の片付け。失敗しても表示は変わらない
			}
			return err
		},
		done: func(err error) {
			if gone {
				c.deleteSub(topic, fmt.Errorf("resubscribe %s: %w", topic, err))
			}
		},
	})
}

func (c *conn) receive(topic string, payload []byte, qos byte, retained bool) {
	c.events.Message(Message{ConnectionID: c.id, Topic: topic, Payload: payload, QoS: qos, Retained: retained})
}

func (c *conn) subIndex(topic string) int {
	return slices.IndexFunc(c.subs, func(s domain.SubscriptionInfo) bool { return s.Topic == topic })
}

func (c *conn) setSub(topic string, qos byte) {
	if i := c.subIndex(topic); i >= 0 {
		c.subs[i].QoS = qos
	} else {
		c.subs = append(c.subs, domain.SubscriptionInfo{Topic: topic, QoS: qos})
	}
	c.changed(nil)
}

func (c *conn) deleteSub(topic string, cause error) {
	i := c.subIndex(topic)
	if i < 0 {
		return
	}
	c.subs = slices.Delete(c.subs, i, i+1)
	c.changed(cause)
}

func wrap(action string, err error) error {
	if err != nil {
		return fmt.Errorf("failed to %s: %w", action, err)
	}
	return nil
}
