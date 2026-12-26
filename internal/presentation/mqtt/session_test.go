package mqttui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/async"
)

var errNetwork = errors.New("network down")

// fakeConns は呼び出しを記録する。通知はテストが events に送る。
type fakeConns struct {
	events domain.Events
	err    error
	scans  chan error // 送った値でスキャンが終わる
	calls  []string
	mu     sync.Mutex
	dialed int
}

func (f *fakeConns) Connect(config domain.ConnectionConfig, subs ...domain.Subscription) (string, error) {
	f.calls = append(f.calls, fmt.Sprintf("connect %s %v", config.Broker, subs))
	if f.err != nil {
		return "", f.err
	}
	f.dialed++
	return fmt.Sprint("conn", f.dialed), nil
}

func (f *fakeConns) call(parts ...any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, strings.TrimSpace(fmt.Sprintln(parts...)))
	return f.err
}

func (f *fakeConns) Disconnect(id string) error { return f.call("disconnect", id) }
func (f *fakeConns) Subscribe(id, topic string, qos byte) error {
	return f.call("subscribe", id, topic, qos)
}

func (f *fakeConns) Publish(id, topic, payload string, qos byte, retain bool) error {
	return f.call("publish", id, topic, payload, qos, retain)
}
func (f *fakeConns) Unsubscribe(id, topic string) error { return f.call("unsubscribe", id, topic) }

func (f *fakeConns) Scan(ctx context.Context, id string) error {
	if err := f.call("scan", id); err != nil {
		return err
	}
	select {
	case err := <-f.scans:
		return err
	case <-ctx.Done():
		return nil
	}
}

type stateTest struct {
	*ui.Tester
	t     *testing.T
	sc    *Screen
	conns *fakeConns
}

func run(t *testing.T, test func(x *stateTest)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		conns := &fakeConns{scans: make(chan error)}
		sc := New(func(events domain.Events) Connections { conns.events = events; return conns }, Stores{}, async.Go{}, async.Go{})
		x := &stateTest{Tester: ui.NewTester(func() { sc.c = ui.Current() }, 800, 600), t: t, sc: sc, conns: conns}
		x.Frame()
		test(x)
		for _, s := range sc.sessions {
			s.stopScan()
		}
	})
}

// settle は溜まった通知と操作の結果を画面に反映する。
func (x *stateTest) settle() {
	time.Sleep(async.Interval)
	synctest.Wait()
	x.Frame()
}

func profile(id string) domain.Profile {
	return domain.Profile{ID: id, Name: "Broker " + id, Scheme: "mqtt", Host: id, Port: 1883}
}

func (x *stateTest) dial(id string) *session {
	s := x.sc.session(id)
	s.connect(profile(id))
	x.status(s, domain.StateConnected, nil)
	return s
}

func subs(topics ...string) []domain.Subscription {
	var out []domain.Subscription
	for _, topic := range topics {
		out = append(out, domain.Subscription{Topic: topic})
	}
	return out
}

func (x *stateTest) status(s *session, state domain.State, cause error, topics ...string) {
	x.conns.events.ConnectionChanged(domain.ConnectionStatus{ID: s.connID, State: state, Cause: cause, Subscriptions: subs(topics...)})
	x.settle()
}

func (x *stateTest) receive(s *session, topics ...string) {
	for _, topic := range topics {
		x.conns.events.MessageReceived(domain.Message{ConnectionID: s.connID, Topic: topic})
	}
}

func (x *stateTest) wantCalls(want ...string) {
	x.t.Helper()
	x.settle()
	if !slices.Equal(x.conns.calls, want) {
		x.t.Errorf("calls %q, want %q", x.conns.calls, want)
	}
	x.conns.calls = nil
}

func (x *stateTest) wantToast(text string) {
	x.t.Helper()
	x.settle()
	if !x.HasText(text) {
		x.t.Errorf("%q の通知がない: %q", text, x.Texts())
	}
}

func (x *stateTest) wantNoToast() {
	x.t.Helper()
	x.settle()
	if texts := x.Texts(); len(texts) != 0 {
		x.t.Errorf("通知が出た: %q", texts)
	}
}

func wantList(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s %q, want %q", what, got, want)
	}
}

func subTopics(s *session) (out []string) {
	for _, sub := range s.subs.Peek() {
		out = append(out, sub.Topic)
	}
	return out
}

func received(history []entry) (out []string) {
	for i := range history {
		out = append(out, history[i].Topic)
	}
	return out
}

func TestSession_KeepsSubscriptionsAndHistoryAcrossConnections(t *testing.T) {
	run(t, func(x *stateTest) {
		s := x.sc.session("a")
		s.connect(profile("a"))
		s.connect(profile("a")) // 2 回目は接続を増やさない。
		x.wantCalls("connect mqtt://a:1883 []")
		x.status(s, domain.StateConnected, nil, "x", "y", "z")
		x.receive(s, "x")
		x.settle()
		s.toggleMute("y")
		first := s.connID

		s.disconnect()
		s.disconnect()
		// 頼む前の状態が遅れて届いても、つながった表示に戻さない。
		x.status(s, domain.StateConnected, nil, "x", "y", "z")
		if got := s.state.Peek(); got != domain.StateClosing {
			t.Errorf("state %v", got)
		}
		s.connect(profile("a")) // 閉じ終わるまではつながない。
		s.unsubscribe("z")      // 閉じ始めた後は画面だけで外し、閉じた知らせで戻さない。
		x.status(s, domain.StateClosed, nil, "x", "y", "z")
		x.wantCalls("disconnect " + first)
		wantList(t, "subs", subTopics(s), "x", "y")

		s.connect(profile("a"))
		x.wantCalls("connect mqtt://a:1883 [{x 0} {y 0}]")
		x.status(s, domain.StateConnected, nil, "x", "y")
		if !s.subs.Peek()[1].muted || s.subs.Peek()[0].muted {
			t.Errorf("ミュートが引き継がれない: %+v", s.subs.Peek())
		}
		// つなぎ直す前の接続の通知は捨てる。
		x.conns.events.ConnectionChanged(domain.ConnectionStatus{ID: first, State: domain.StateClosed, Cause: errNetwork})
		x.conns.events.MessageReceived(domain.Message{ConnectionID: first, Topic: "x"})
		x.wantNoToast()
		if s.state.Peek() != domain.StateConnected {
			t.Error("前の接続の通知で状態が変わった")
		}
		wantList(t, "history", received(s.history.Peek()), "x")
	})
}

func TestSession_ConnectionFailures(t *testing.T) {
	run(t, func(x *stateTest) {
		s := x.sc.session("a")
		x.conns.err = errNetwork
		s.connect(profile("a"))
		x.wantToast("Failed to connect to Broker a")
		x.conns.err = nil
		s.connect(profile("a")) // 始められなかった後も、もう一度つなげる。
		x.status(s, domain.StateClosed, errNetwork)
		x.wantToast("Connection to Broker a failed")
		s.connect(profile("a"))
		x.status(s, domain.StateConnected, nil, "x", "y")
		x.status(s, domain.StateReconnecting, errNetwork, "x", "y")
		x.wantToast("Connection to Broker a was lost")
		x.status(s, domain.StateConnected, nil, "x", "y")
		x.status(s, domain.StateConnected, errNetwork, "y")
		x.wantToast("Subscription to x was dropped")
		wantList(t, "subs", subTopics(s), "y")
	})
}

func TestSession_Unsubscribe(t *testing.T) {
	run(t, func(x *stateTest) {
		s := x.dial("a")
		x.status(s, domain.StateConnected, nil, "x", "y")
		x.conns.err = &cmn.NotFoundError{Resource: "connection", ID: "conn1"}
		s.unsubscribe("x") // 待つ間に閉じた接続なら、一覧から外すだけでよい。
		x.wantNoToast()
		wantList(t, "subs", subTopics(s), "y")
		x.conns.err = errNetwork
		s.unsubscribe("y")
		x.wantToast("Failed to unsubscribe from y")
		wantList(t, "subs", subTopics(s), "y")
		var ok bool
		s.subscribe("z", 0, func(v bool) { ok = v })
		x.wantToast("Failed to subscribe to z")
		if ok {
			t.Error("失敗したのに ok")
		}
	})
}

func TestSession_Mute(t *testing.T) {
	run(t, func(x *stateTest) {
		s := x.dial("a")
		x.receive(s, "early") // 購読の知らせより先に届いた、保持されたメッセージ。
		x.status(s, domain.StateConnected, nil, "early", "s/#", "s/a")
		x.receive(s, "s/1", "s/2")
		s.toggleMute("s/#") // まだ反映していない受信にも効く。
		x.settle()
		x.receive(s, "s/a") // ミュートしていない購読にも一致する。
		x.settle()
		wantList(t, "history", received(s.history.Peek()), "s/a", "early")
		s.toggleMute("s/#")
		x.receive(s, "s/3")
		x.settle()
		wantList(t, "history", received(s.history.Peek()), "s/3", "s/a", "early")
	})
}

func TestSession_Filter(t *testing.T) {
	run(t, func(x *stateTest) {
		s := x.dial("a")
		x.status(s, domain.StateConnected, nil, "$share/g/s/+", "t")
		x.receive(s, "s/1", "t", "s/2")
		x.settle()
		other := x.dial("b") // ほかのプロファイルとは混ざらない。
		x.receive(other, "s/1")
		x.settle()
		wantList(t, "options", filterTopics(s.subs.Peek(), s.history.Peek()), "$share/g/s/+", "s/1", "s/2", "t")
		for filter, want := range map[string][]string{
			"": {"s/2", "t", "s/1"}, "$share/g/s/+": {"s/2", "s/1"}, "s/1": {"s/1"},
		} {
			wantList(t, filter, received(filterHistory(s.history.Peek(), filter)), want...)
		}
		s.filter.Set("s/1")
		x.receive(s, "t")
		x.settle()
		if s.filter.Peek() != "s/1" {
			t.Error("選択肢に残っている絞り込みが外れた")
		}
		x.status(s, domain.StateConnected, nil, "t") // 絞り込んでいた購読がなくなった。
		if got := s.filter.Peek(); got != "" {
			t.Errorf("filter %q", got)
		}
		s.filter.Set("t")
		s.setHistory(nil)
		if s.filter.Peek() != "t" {
			t.Error("履歴を消したら、購読での絞り込みが外れた")
		}
	})
}

func TestSession_Scan(t *testing.T) {
	run(t, func(x *stateTest) {
		s := x.dial("a")
		found := func(topics ...string) {
			for _, topic := range topics {
				x.conns.events.TopicFound(s.connID, topic)
			}
			x.settle()
		}
		found("early")
		s.startScan()
		s.startScan()
		found("x", "y", "x")
		found("y", "z")
		wantList(t, "topics", s.topics.Peek(), "x", "y", "z")
		s.stopScan()
		found("late")
		wantList(t, "topics", s.topics.Peek(), "x", "y", "z")

		s.startScan() // 前のスキャンの終わりが届いても、続く。
		s.stopScan()
		s.startScan()
		x.settle()
		if !s.scanning.Peek() || len(s.topics.Peek()) != 0 {
			t.Errorf("scanning %t, topics %v", s.scanning.Peek(), s.topics.Peek())
		}
		x.wantNoToast()
		x.conns.scans <- errNetwork
		x.wantToast("Topic scan of Broker a stopped")
		if s.scanning.Peek() {
			t.Error("切れたのにスキャン中のまま")
		}
		s.startScan()
		x.status(s, domain.StateClosed, nil)
		if s.scanning.Peek() {
			t.Error("閉じたのにスキャン中のまま")
		}
	})
}

// 反映が追いつかない間は新着を捨てる。状態の変化は捨てず、メモリーも増え続けない。
func TestScreen_Overload(t *testing.T) {
	run(t, func(x *stateTest) {
		s := x.dial("a")
		x.status(s, domain.StateConnected, nil, "#")
		s.startScan()
		send := func(prefix string, n int) {
			for i := range n {
				topic := fmt.Sprint(prefix, i)
				x.receive(s, topic)
				x.conns.events.TopicFound(s.connID, topic)
			}
		}
		send("a", maxQueued+1000)
		x.conns.events.ConnectionChanged(domain.ConnectionStatus{ID: s.connID, State: domain.StateReconnecting, Subscriptions: subs("#")})
		x.settle()
		history, topics := s.history.Peek(), s.topics.Peek()
		if len(history) != maxHistory || history[0].Topic != "a4999" || x.sc.dropped.Peek() != 1000 {
			t.Errorf("履歴 %d 件、先頭 %s、捨てた数 %d", len(history), history[0].Topic, x.sc.dropped.Peek())
		}
		if len(topics) != maxTopics || topics[maxTopics-1] != "a4999" {
			t.Errorf("トピック %d 件、末尾 %s", len(topics), topics[len(topics)-1])
		}
		if s.state.Peek() != domain.StateReconnecting {
			t.Error("状態の変化が捨てられた")
		}
		send("b", 1)
		x.settle()
		history = s.history.Peek()
		if len(history) != maxHistory || history[0].Topic != "b0" || history[maxHistory-1].Topic != "a1" {
			t.Errorf("履歴 %d 件、%s〜%s", len(history), history[0].Topic, history[len(history)-1].Topic)
		}
	})
}
