package mqttapp

import (
	"errors"
	"fmt"
	"slices"
	"time"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
)

func (c *conn) publish(topic, payload string, qos byte, retain bool, reply func(error)) {
	c.enqueue(op{
		run:  func() error { return wrap("failed to publish", c.client.Publish(topic, qos, retain, payload)) },
		done: reply,
	})
}

func (c *conn) subscribe(topic string, qos byte, reply func(error)) {
	if c.state == domain.StateConnecting {
		c.setSub(topic, qos)
		reply(nil)
		return
	}
	c.enqueue(op{
		run: func() error { return wrap("failed to subscribe", c.client.Subscribe(topic, qos, c.receive)) },
		done: func(err error) {
			if err == nil {
				c.setSub(topic, qos)
			}
			reply(err)
		},
	})
}

func (c *conn) unsubscribe(topic string, reply func(error)) {
	if c.state == domain.StateConnecting {
		c.deleteSub(topic, nil)
		reply(nil)
		return
	}
	c.enqueue(op{
		run: func() error { return wrap("failed to unsubscribe", c.client.Unsubscribe(topic)) },
		done: func(err error) {
			// 応答がなくても、client はもう受信を渡さない。残すと、購読中なのに届かない表示になる。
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
	var dropped bool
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
			// 開いたまま失敗したものは、張り直す機会がもう来ないので外す。
			dropped = err != nil && (errors.Is(err, domain.ErrSubscriptionRejected) || c.client.IsConnected())
			if !dropped {
				return err
			}
			// 応答がないだけでブローカーは受理したかもしれず、client にも受信の渡し先が残っているので、解除して片付ける。
			return errors.Join(err, wrap("failed to clean up", c.client.Unsubscribe(topic)))
		},
		done: func(err error) {
			if dropped {
				c.deleteSub(topic, wrap("failed to resubscribe to "+topic, err))
			}
		},
	})
}

func (c *conn) receive(topic string, payload []byte, qos byte, retained bool) {
	c.events.MessageReceived(domain.Message{
		Time: time.Now(), ConnectionID: c.id, Topic: topic, Payload: payload, QoS: qos, Retained: retained,
	})
}

func (c *conn) subIndex(topic string) int {
	return slices.IndexFunc(c.subs, func(s domain.Subscription) bool { return s.Topic == topic })
}

func (c *conn) setSub(topic string, qos byte) {
	if i := c.subIndex(topic); i >= 0 {
		c.subs[i].QoS = qos
	} else {
		c.subs = append(c.subs, domain.Subscription{Topic: topic, QoS: qos})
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

func wrap(message string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", message, err)
	}
	return nil
}
