package mqttapp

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

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/testutil"
)

// shutdownLimit は後始末を待つ上限。synctest の中なので、固まらない限り実際には待たない。
const shutdownLimit = time.Minute

var errNetwork = errors.New("network down")

// recorder は通知を順に記録する。
type recorder struct {
	statuses []domain.ConnectionStatus
	messages []domain.Message
	topics   []string
	mu       sync.Mutex
}

func (r *recorder) ConnectionChanged(s domain.ConnectionStatus) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.statuses = append(r.statuses, s)
}

func (r *recorder) MessageReceived(m domain.Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.messages = append(r.messages, m)
}

func (r *recorder) TopicFound(_, topic string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.topics = append(r.topics, topic)
}

// fakeClient は操作を記録する。gate に入れた操作は、チャンネルが閉じるまで戻らない。
type fakeClient struct {
	config      domain.ConnectionConfig
	onConnected func()
	onLost      func(error)
	gate        map[string]chan struct{}
	fail        map[string]error
	handlers    map[string]domain.MessageHandler
	calls       []string
	mu          sync.Mutex
	running     int
	overlapped  bool
	connected   bool
}

func (f *fakeClient) do(ctx context.Context, call string) error {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.running++
	f.overlapped = f.overlapped || f.running > 1
	gate, err := f.gate[call], f.fail[call]
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.running--
	}()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

func (f *fakeClient) Connect(ctx context.Context) error {
	if err := f.do(ctx, "connect"); err != nil {
		return err
	}
	f.setConnected(true)
	go f.onConnected()
	return nil
}

func (f *fakeClient) Disconnect(uint) {
	_ = f.do(context.Background(), "disconnect")
	f.setConnected(false)
}

func (f *fakeClient) Publish(topic string, qos byte, retained bool, payload string) error {
	return f.do(context.Background(), fmt.Sprintf("publish %s %s %d %t", topic, payload, qos, retained))
}

func (f *fakeClient) Subscribe(topic string, qos byte, h domain.MessageHandler) error {
	f.mu.Lock()
	f.handlers[topic] = h
	f.mu.Unlock()
	return f.do(context.Background(), fmt.Sprintf("subscribe %s %d", topic, qos))
}

func (f *fakeClient) Unsubscribe(topic string) error {
	return f.do(context.Background(), "unsubscribe "+topic)
}

func (f *fakeClient) IsConnected() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.connected
}

func (f *fakeClient) setConnected(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.connected = v
}

// block は call を、返した関数を呼ぶまで戻らないようにする。
func (f *fakeClient) block(call string) (release func()) {
	gate := make(chan struct{})
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gate[call] = gate
	return func() { close(gate) }
}

func (f *fakeClient) setFail(call string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail[call] = err
}

// history は進めるところまで進めてから、呼ばれた操作を順に返す。
func (f *fakeClient) history() []string {
	synctest.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// lose は接続が切れたことに、reconnect はつながり直したことにする。
func (f *fakeClient) lose() {
	f.setConnected(false)
	f.onLost(errNetwork)
}

func (f *fakeClient) reconnect() {
	f.setConnected(true)
	f.onConnected()
}

// harness は Connections と、作られたクライアントを持つ。setup は次に作るクライアントの準備。
type harness struct {
	*Connections
	t       *testing.T
	rec     *recorder
	setup   func(f *fakeClient)
	clients []*fakeClient
	mu      sync.Mutex
}

// run は synctest の中で test を動かし、最後に全部の接続が片付くことを確かめる。
func run(t *testing.T, test func(h *harness)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		h := &harness{t: t, rec: &recorder{}, setup: func(*fakeClient) {}}
		h.Connections = NewConnections(h.newClient, h.rec, testutil.NoopLogger{})
		test(h)
		if !h.Shutdown(shutdownLimit) {
			t.Error("終了処理が終わらない")
		}
		for _, f := range h.clients {
			if f.overlapped {
				t.Errorf("client の操作が重なった: %v", f.calls)
			}
			if f.connected {
				t.Errorf("切断されずに残った: %v", f.calls)
			}
		}
	})
}

func (h *harness) newClient(config domain.ConnectionConfig, onConnected func(), onLost func(error)) domain.BrokerClient {
	f := &fakeClient{
		config: config, onConnected: onConnected, onLost: onLost,
		gate: map[string]chan struct{}{}, fail: map[string]error{}, handlers: map[string]domain.MessageHandler{},
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.setup(f)
	h.clients = append(h.clients, f)
	return f
}

// dial は接続を始め、進めるところまで進める。
func (h *harness) dial() (string, *fakeClient) {
	h.t.Helper()
	id, err := h.Connect(domain.ConnectionConfig{Broker: "tcp://localhost:1883"})
	if err != nil {
		h.t.Fatal(err)
	}
	synctest.Wait()
	return id, h.clients[len(h.clients)-1]
}

func (h *harness) last() domain.ConnectionStatus {
	synctest.Wait()
	h.rec.mu.Lock()
	defer h.rec.mu.Unlock()
	return h.rec.statuses[len(h.rec.statuses)-1]
}

func (h *harness) wantStates(want ...domain.State) {
	h.t.Helper()
	h.last()
	var got []domain.State
	for i := range h.rec.statuses {
		got = append(got, h.rec.statuses[i].State)
	}
	if !slices.Equal(got, want) {
		h.t.Errorf("states %v, want %v", got, want)
	}
}

func (h *harness) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

func isNotFound(err error) bool {
	_, ok := errors.AsType[*cmn.NotFoundError](err)
	return ok
}

// start は fn を別の goroutine で始め、進めるところまで進める。
func start(fn func() error) <-chan error {
	ch := make(chan error, 1)
	go func() { ch <- fn() }()
	synctest.Wait()
	return ch
}

func pending(ch <-chan error) bool {
	synctest.Wait()
	return len(ch) == 0
}

func TestConnections_Lifecycle(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		if !strings.HasPrefix(f.config.ClientID, "wirexa-") {
			t.Errorf("client ID %q", f.config.ClientID)
		}
		h.must(h.Disconnect(id))
		h.wantStates(domain.StateConnecting, domain.StateConnected, domain.StateClosing, domain.StateClosed)
		if h.last().Cause != nil || h.last().ID != id {
			t.Errorf("last %+v", h.last())
		}
		if !isNotFound(h.Disconnect(id)) || !isNotFound(h.Disconnect("unknown")) {
			t.Error("ない接続を切断できた")
		}
		synctest.Wait()
		if len(h.conns) != 0 {
			t.Error("閉じた接続が表に残っている")
		}
	})
}

func TestConnections_ConnectValidatesAndKeepsClientID(t *testing.T) {
	run(t, func(h *harness) {
		for _, config := range []domain.ConnectionConfig{{}, {Broker: "http://localhost", UseTLS: true}} {
			if _, err := h.Connect(config); err == nil {
				t.Errorf("%+v で接続できた", config)
			}
		}
		_, err := h.Connect(domain.ConnectionConfig{Broker: "tcp://localhost", ClientID: "mine"})
		h.must(err)
		if len(h.clients) != 1 || h.clients[0].config.ClientID != "mine" {
			t.Errorf("clients %+v", h.clients)
		}
	})
}

func TestConnections_ConnectFailure(t *testing.T) {
	run(t, func(h *harness) {
		h.setup = func(f *fakeClient) { f.fail["connect"] = errNetwork }
		id, _ := h.dial()
		h.wantStates(domain.StateConnecting, domain.StateClosed)
		if !errors.Is(h.last().Cause, errNetwork) {
			t.Errorf("cause %v", h.last().Cause)
		}
		if !isNotFound(h.Disconnect(id)) {
			t.Error("失敗した接続が残っている")
		}
	})
}

func TestConnections_DisconnectWhileConnecting(t *testing.T) {
	run(t, func(h *harness) {
		h.setup = func(f *fakeClient) { f.block("connect") }
		id, _ := h.dial()
		h.must(h.Disconnect(id))
		h.wantStates(domain.StateConnecting, domain.StateClosing, domain.StateClosed)
		if h.last().Cause != nil {
			t.Errorf("自分で切ったのに失敗になった: %v", h.last().Cause)
		}
	})
}

func TestConnections_Reconnect(t *testing.T) {
	run(t, func(h *harness) {
		_, f := h.dial()
		f.lose()
		if last := h.last(); last.State != domain.StateReconnecting || !errors.Is(last.Cause, errNetwork) {
			t.Errorf("last %+v", last)
		}
		f.reconnect()
		if last := h.last(); last.State != domain.StateConnected || last.Cause != nil {
			t.Errorf("last %+v", last)
		}
	})
}

// 確立と切断の通知が逆の順で届いても、最後は実際の接続の状態になる。
func TestConnections_CallbacksOutOfOrder(t *testing.T) {
	run(t, func(h *harness) {
		_, f := h.dial()
		f.lose()
		f.onConnected() // 遅れて届いた、1 つ前の確立の通知。
		if got := h.last().State; got != domain.StateReconnecting {
			t.Errorf("state %v, want Reconnecting", got)
		}
	})
}

// 切断した後に届いた通知で、閉じた接続を生き返らせない。
func TestConnections_CallbacksAfterDisconnect(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		release := f.block("disconnect")
		done := start(func() error { return h.Disconnect(id) })
		f.onLost(errNetwork)
		f.onConnected()
		if !pending(done) {
			t.Error("切断が終わる前に戻った")
		}
		if !isNotFound(h.Disconnect(id)) {
			t.Error("切断中の接続をもう一度切断できた")
		}
		release()
		h.must(<-done)
		f.onConnected()
		h.wantStates(domain.StateConnecting, domain.StateConnected, domain.StateClosing, domain.StateClosed)
	})
}

func TestConnections_Shutdown(t *testing.T) {
	run(t, func(h *harness) {
		h.dial()
		h.dial()
		h.setup = func(f *fakeClient) { f.block("connect") }
		h.dial() // 接続の途中
		before := len(h.rec.statuses)
		if !h.Shutdown(shutdownLimit) {
			t.Fatal("終わらない")
		}
		if after := len(h.rec.statuses); after != before {
			t.Errorf("終了処理の間に知らせた: %+v", h.rec.statuses[before:])
		}
		if _, err := h.Connect(domain.ConnectionConfig{Broker: "tcp://localhost"}); !errors.Is(err, cmn.ErrShuttingDown) {
			t.Errorf("err %v", err)
		}
	})
}

// 切断の途中で終了したら、その切断も待つ。戻らないときは上限で抜ける。
func TestConnections_ShutdownWaitsForDisconnect(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		release := f.block("disconnect")
		done := start(func() error { return h.Disconnect(id) })
		if h.Shutdown(3 * time.Second) {
			t.Error("終わっていないのに true")
		}
		release()
		h.must(<-done)
		h.wantStates(domain.StateConnecting, domain.StateConnected, domain.StateClosing)
	})
}

// 多数の操作を無秩序に重ねる。run の後始末が、操作の重なりと切断漏れも確かめる。
func TestConnections_Concurrent(t *testing.T) {
	for range 30 {
		run(t, func(h *harness) {
			var wg sync.WaitGroup
			for range 4 {
				wg.Go(func() {
					id, err := h.Connect(domain.ConnectionConfig{Broker: "tcp://localhost"})
					if err != nil {
						return // もう終了が始まっている。
					}
					for _, fn := range []func(){
						func() { _ = h.Subscribe(id, "a", 1) },
						func() { _ = h.Unsubscribe(id, "a") },
						func() { _ = h.Publish(id, "a", "x", 0, false) },
						func() { _ = h.Scan(h.t.Context(), id) },
						func() {
							ctx, stop := context.WithTimeout(h.t.Context(), time.Millisecond)
							defer stop()
							_ = h.Scan(ctx, id)
						},
						func() { _ = h.Disconnect(id) },
						func() { _ = h.Disconnect(id) },
					} {
						wg.Go(fn)
					}
				})
			}
			wg.Go(func() { h.Shutdown(shutdownLimit) })
			wg.Wait()
		})
	}
}
