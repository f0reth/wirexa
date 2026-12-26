package mqttapp

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
)

// wantCalls は、before 番目から後に client に届いた操作を確かめる。
func (h *harness) wantCalls(f *fakeClient, before int, want ...string) {
	h.t.Helper()
	if got := f.history()[before:]; !slices.Equal(got, want) {
		h.t.Errorf("calls %q, want %q", got, want)
	}
}

// wantSubs は画面に見える購読を確かめる。
func (h *harness) wantSubs(want ...domain.Subscription) {
	h.t.Helper()
	if got := h.last().Subscriptions; !slices.Equal(got, want) {
		h.t.Errorf("subscriptions %v, want %v", got, want)
	}
}

func sub(topic string, qos byte) domain.Subscription {
	return domain.Subscription{Topic: topic, QoS: qos}
}

func TestPublish(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		h.must(h.Publish(id, "a/b", "hello", 2, true))
		h.wantCalls(f, 1, "publish a/b hello 2 true")
		f.setFail("publish a  0 false", errNetwork)
		if err := h.Publish(id, "a", "", 0, false); !errors.Is(err, errNetwork) {
			t.Errorf("err %v", err)
		}
		if !isNotFound(h.Publish("unknown", "a", "", 0, false)) {
			t.Error("ない接続から送れた")
		}
	})
}

// 誤った入力は、ブローカーへ送る前に拒否する。
func TestInvalidInput(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		for name, err := range map[string]error{
			"空のトピックへ発行":    h.Publish(id, "", "x", 0, false),
			"ワイルドカードへ発行":   h.Publish(id, "a/#", "x", 0, false),
			"QoS 3 で発行":    h.Publish(id, "a", "x", 3, false),
			"誤ったフィルターを購読":  h.Subscribe(id, "a/#/b", 0),
			"QoS 3 で購読":    h.Subscribe(id, "a", 3),
			"空のフィルターを購読解除": h.Unsubscribe(id, ""),
		} {
			if _, ok := errors.AsType[*cmn.ValidationError](err); !ok {
				t.Errorf("%s: err %v", name, err)
			}
		}
		h.wantCalls(f, 1)
	})
}

func TestSubscribe(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		h.must(h.Subscribe(id, "b", 0))
		h.must(h.Subscribe(id, "a", 1))
		before := h.last()
		h.must(h.Subscribe(id, "b", 2)) // QoS だけを変え、順は保つ。
		h.wantSubs(sub("b", 2), sub("a", 1))
		if before.Subscriptions[0].QoS != 0 {
			t.Error("渡したスナップショットが後から変わった")
		}

		f.handlers["b"]("b", []byte{0xff, 0x00}, 1, true)
		if len(h.rec.messages) != 1 {
			t.Fatalf("messages %+v", h.rec.messages)
		}
		m := h.rec.messages[0]
		if m.ConnectionID != id || m.Topic != "b" || string(m.Payload) != "\xff\x00" || m.QoS != 1 || !m.Retained || m.Time.IsZero() {
			t.Errorf("message %+v", m)
		}

		f.setFail("subscribe c 0", domain.ErrSubscriptionRejected)
		if err := h.Subscribe(id, "c", 0); !errors.Is(err, domain.ErrSubscriptionRejected) {
			t.Errorf("err %v", err)
		}
		h.wantSubs(sub("b", 2), sub("a", 1))
	})
}

func TestUnsubscribe(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		for _, topic := range []string{"ok", "timeout", "failed"} {
			h.must(h.Subscribe(id, topic, 0))
		}
		f.setFail("unsubscribe timeout", domain.ErrAckTimeout)
		f.setFail("unsubscribe failed", errNetwork)
		h.must(h.Unsubscribe(id, "ok"))
		if err := h.Unsubscribe(id, "timeout"); !errors.Is(err, domain.ErrAckTimeout) {
			t.Errorf("err %v", err)
		}
		if err := h.Unsubscribe(id, "failed"); !errors.Is(err, errNetwork) {
			t.Errorf("err %v", err)
		}
		h.wantSubs(sub("failed", 0))
	})
}

func TestSubscribe_BeforeConnected(t *testing.T) {
	run(t, func(h *harness) {
		var release func()
		h.setup = func(f *fakeClient) { release = f.block("connect") }
		id, f := h.dial()
		h.must(h.Subscribe(id, "gone", 0))
		h.must(h.Subscribe(id, "a", 0))
		h.must(h.Subscribe(id, "b", 1))
		h.must(h.Subscribe(id, "a", 2))
		h.must(h.Unsubscribe(id, "gone"))
		h.wantSubs(sub("a", 2), sub("b", 1))
		release()
		h.wantCalls(f, 0, "connect", "subscribe a 2", "subscribe b 1")
	})
}

// 切れている間の購読と解除は、つながり直したときに反映する。
func TestSubscribe_WhileReconnecting(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		h.must(h.Subscribe(id, "a", 0))
		h.must(h.Subscribe(id, "b", 0))
		f.lose()
		synctest.Wait()
		h.must(h.Unsubscribe(id, "a"))
		h.must(h.Subscribe(id, "c", 1))
		h.wantSubs(sub("b", 0), sub("c", 1))
		f.reconnect()
		h.wantCalls(f, 3, "subscribe b 0", "subscribe c 1")
	})
}

func TestConnect_WithSubscriptions(t *testing.T) {
	run(t, func(h *harness) {
		subs := []domain.Subscription{sub("a", 1), sub("b", 0)}
		id, err := h.Connect(domain.ConnectionConfig{Broker: "tcp://localhost"}, subs...)
		h.must(err)
		h.wantCalls(h.clients[0], 0, "connect", "subscribe a 1", "subscribe b 0")
		h.wantSubs(subs...)
		h.must(h.Unsubscribe(id, "a"))
		if subs[0] != sub("a", 1) {
			t.Error("渡した購読を書き換えた")
		}
	})
}

// 購読の応答を待つ間に切断する。実行中の購読は終わりまで待ち、後ろで待つ操作はやめる。
func TestDisconnect_WhileSubscribing(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		release := f.block("subscribe a 0")
		subscribed := start(func() error { return h.Subscribe(id, "a", 0) })
		published := start(func() error { return h.Publish(id, "b", "", 0, false) })
		disconnected := start(func() error { return h.Disconnect(id) })
		if err := <-published; !isNotFound(err) {
			t.Errorf("待っていた発行: %v", err)
		}
		h.wantCalls(f, 1, "subscribe a 0")
		release()
		h.must(<-subscribed)
		h.must(<-disconnected)
		h.wantCalls(f, 1, "subscribe a 0", "disconnect")
	})
}

// 張り直しの間に購読を解除する。解除は張り直しの後に送られ、ブローカー側にも残らない。
func TestUnsubscribe_WhileResubscribing(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		h.must(h.Subscribe(id, "a", 0))
		h.must(h.Subscribe(id, "b", 0))
		release := f.block("subscribe a 0")
		f.lose()
		f.reconnect()
		unsubscribed := start(func() error { return h.Unsubscribe(id, "b") })
		release()
		h.must(<-unsubscribed)
		h.wantSubs(sub("a", 0))
		h.wantCalls(f, 3, "subscribe a 0", "subscribe b 0", "unsubscribe b")
	})
}

// 解除の応答を待つ間に再接続する。解除したものを張り直すと、ブローカー側にだけ購読が残る。
func TestReconnect_WhileUnsubscribing(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		h.must(h.Subscribe(id, "a", 0))
		h.must(h.Subscribe(id, "b", 0))
		release := f.block("unsubscribe a")
		unsubscribed := start(func() error { return h.Unsubscribe(id, "a") })
		f.lose()
		f.reconnect()
		release()
		h.must(<-unsubscribed)
		h.wantCalls(f, 3, "unsubscribe a", "subscribe b 0")
	})
}

// 張り直しの間に QoS を変えると、待っている張り直しも含めて最後は新しい QoS になる。
func TestReconnect_UsesLatestQoS(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		h.must(h.Subscribe(id, "a", 0))
		release := f.block("subscribe a 1")
		subscribed := start(func() error { return h.Subscribe(id, "a", 1) })
		f.lose()
		f.reconnect()
		release()
		h.must(<-subscribed)
		h.wantCalls(f, 2, "subscribe a 1", "subscribe a 1")
		h.wantSubs(sub("a", 1))
	})
}

// 拒否された張り直しと、開いたまま失敗した張り直しは外して知らせる。
func TestReconnect_DropsFailedSubscriptions(t *testing.T) {
	for _, failure := range []error{domain.ErrSubscriptionRejected, domain.ErrAckTimeout} {
		run(t, func(h *harness) {
			id, f := h.dial()
			h.must(h.Subscribe(id, "a", 0))
			h.must(h.Subscribe(id, "b", 0))
			f.setFail("subscribe a 0", failure)
			f.lose()
			f.reconnect()
			h.wantSubs(sub("b", 0))
			h.wantCalls(f, 3, "subscribe a 0", "unsubscribe a", "subscribe b 0")
			if cause := h.last().Cause; !errors.Is(cause, failure) || !strings.Contains(cause.Error(), "resubscribe to a") {
				t.Errorf("cause %v", cause)
			}
		})
	}
}

// 接続が切れて失敗した張り直しは残し、次の再接続に任せる。
func TestReconnect_KeepsSubscriptionsWhenLostAgain(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		h.must(h.Subscribe(id, "a", 0))
		f.setFail("subscribe a 0", errNetwork)
		f.lose()
		f.onConnected() // つながった通知の直後に、もう切れている。
		h.wantCalls(f, 2, "subscribe a 0")
		h.wantSubs(sub("a", 0))
		f.setFail("subscribe a 0", nil)
		f.reconnect()
		h.wantCalls(f, 2, "subscribe a 0", "subscribe a 0")
	})
}
