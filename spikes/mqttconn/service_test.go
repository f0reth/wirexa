package mqttconn

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
)

const waitLimit = 5 * time.Second

// recorder は通知を順に記録する。
type recorder struct {
	statuses []Status
	messages []Message
	topics   []string
	mu       sync.Mutex
}

func (r *recorder) Changed(s Status) { r.mu.Lock(); r.statuses = append(r.statuses, s); r.mu.Unlock() }

func (r *recorder) Message(m Message) { r.mu.Lock(); r.messages = append(r.messages, m); r.mu.Unlock() }

func (r *recorder) Topic(_, topic string) {
	r.mu.Lock()
	r.topics = append(r.topics, topic)
	r.mu.Unlock()
}

func (r *recorder) all() []Status { r.mu.Lock(); defer r.mu.Unlock(); return slices.Clone(r.statuses) }

func (r *recorder) received() []Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.messages)
}

func (r *recorder) scannedTopics() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.topics)
}

func (r *recorder) last() Status {
	all := r.all()
	if len(all) == 0 {
		return Status{State: -1}
	}
	return all[len(all)-1]
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(waitLimit); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("待っても起きない: %s", what)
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

func (f *fakeClient) begin(call string) error {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.running++
	f.overlapped = f.overlapped || f.running > 1
	gate, err := f.gate[call], f.fail[call]
	f.mu.Unlock()
	if gate != nil {
		<-gate
	}
	return err
}

func (f *fakeClient) end() { f.mu.Lock(); f.running--; f.mu.Unlock() }

func (f *fakeClient) Connect(ctx context.Context) error {
	defer f.end()
	f.mu.Lock()
	gate := f.gate["connect"]
	f.mu.Unlock()
	f.setGate("connect", nil)
	err := f.begin("connect")
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err != nil {
		return err
	}
	f.setConnected(true)
	go f.onConnected()
	return nil
}

func (f *fakeClient) Disconnect(uint) {
	defer f.end()
	_ = f.begin("disconnect")
	f.setConnected(false)
}

func (f *fakeClient) Publish(topic string, _ byte, _ bool, _ string) error {
	defer f.end()
	return f.begin("publish " + topic)
}

func (f *fakeClient) Subscribe(topic string, qos byte, h domain.MessageHandler) error {
	defer f.end()
	f.mu.Lock()
	f.handlers[topic] = h
	f.mu.Unlock()
	return f.begin(fmt.Sprintf("subscribe %s %d", topic, qos))
}

func (f *fakeClient) Unsubscribe(topic string) error {
	defer f.end()
	return f.begin("unsubscribe " + topic)
}

func (f *fakeClient) IsConnected() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.connected }

func (f *fakeClient) setConnected(v bool) { f.mu.Lock(); f.connected = v; f.mu.Unlock() }

func (f *fakeClient) setFail(c string, e error) { f.mu.Lock(); f.fail[c] = e; f.mu.Unlock() }

func (f *fakeClient) setGate(c string, g chan struct{}) { f.mu.Lock(); f.gate[c] = g; f.mu.Unlock() }

func (f *fakeClient) handler(t string) domain.MessageHandler {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.handlers[t]
}

func (f *fakeClient) history() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}
func (f *fakeClient) called(call string) bool { return slices.Contains(f.history(), call) }

// lose は接続が切れたことにし、reconnect はつながり直したことにする。
func (f *fakeClient) lose()      { f.setConnected(false); f.onLost(errors.New("network down")) }
func (f *fakeClient) reconnect() { f.setConnected(true); f.onConnected() }

// harness は Service と、作られたクライアントを持つ。setup は次に作るクライアントの準備。
type harness struct {
	*Service
	rec     *recorder
	setup   func(f *fakeClient)
	clients []*fakeClient
	mu      sync.Mutex
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{rec: &recorder{}, setup: func(*fakeClient) {}}
	h.Service = NewService(h.rec, func(config domain.ConnectionConfig, onConnected func(), onLost func(error)) domain.BrokerClient {
		f := &fakeClient{
			config: config, onConnected: onConnected, onLost: onLost,
			gate: map[string]chan struct{}{}, fail: map[string]error{}, handlers: map[string]domain.MessageHandler{},
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		h.setup(f)
		h.clients = append(h.clients, f)
		return f
	})
	t.Cleanup(func() {
		if !h.Shutdown(waitLimit) {
			t.Error("終了処理が終わらない")
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, f := range h.clients {
			f.mu.Lock()
			if f.overlapped {
				t.Errorf("client の操作が重なった: %v", f.calls)
			}
			if f.connected {
				t.Errorf("切断されずに残った: %v", f.calls)
			}
			f.mu.Unlock()
		}
	})
	return h
}

func (h *harness) client(i int) *fakeClient { h.mu.Lock(); defer h.mu.Unlock(); return h.clients[i] }

func (h *harness) prepare(setup func(f *fakeClient)) { h.mu.Lock(); h.setup = setup; h.mu.Unlock() }

func (h *harness) dial(t *testing.T) string {
	t.Helper()
	id, err := h.Connect(domain.ConnectionConfig{Broker: "tcp://localhost:1883", ProfileID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (h *harness) connected(t *testing.T) (string, *fakeClient) {
	t.Helper()
	id := h.dial(t)
	eventually(t, "接続", func() bool { return h.rec.last().State == Connected })
	return id, h.client(0)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func isNotFound(err error) bool {
	_, ok := errors.AsType[*cmn.NotFoundError](err)
	return ok
}

func async(fn func() error) <-chan error {
	ch := make(chan error, 1)
	go func() { ch <- fn() }()
	return ch
}

func await(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(waitLimit):
		t.Fatal("戻らない")
		return nil
	}
}

func states(all []Status) []State {
	var out []State
	for i := range all {
		if state := all[i].State; len(out) == 0 || out[len(out)-1] != state {
			out = append(out, state)
		}
	}
	return out
}

func TestLifecycle(t *testing.T) {
	h := newHarness(t)
	id, f := h.connected(t)
	must(t, h.Disconnect(id))
	if got, want := states(h.rec.all()), []State{Connecting, Connected, Closing, Closed}; !slices.Equal(got, want) {
		t.Errorf("states %v, want %v", got, want)
	}
	if !isNotFound(h.Disconnect(id)) || !isNotFound(h.Publish(id, "a", "", 0, false)) {
		t.Error("閉じた接続を操作できた")
	}
	if !f.called("disconnect") {
		t.Error("切断していない")
	}
}

func TestConnectFailureReportsCauseOnce(t *testing.T) {
	h := newHarness(t)
	refused := errors.New("refused")
	h.prepare(func(f *fakeClient) { f.fail["connect"] = refused })
	id := h.dial(t)
	eventually(t, "失敗の通知", func() bool { return h.rec.last().State == Closed })
	if !errors.Is(h.rec.last().Cause, refused) {
		t.Errorf("cause %v", h.rec.last().Cause)
	}
	eventually(t, "表から消える", func() bool { return isNotFound(h.Disconnect(id)) })
}

// 接続の途中で切断する。
func TestDisconnectWhileConnecting(t *testing.T) {
	h := newHarness(t)
	h.prepare(func(f *fakeClient) { f.gate["connect"] = make(chan struct{}) })
	id := h.dial(t)
	eventually(t, "接続の開始", func() bool { return h.client(0).called("connect") })
	must(t, await(t, async(func() error { return h.Disconnect(id) })))
	if got, want := states(h.rec.all()), []State{Connecting, Closing, Closed}; !slices.Equal(got, want) {
		t.Errorf("states %v, want %v", got, want)
	}
	if h.rec.last().Cause != nil {
		t.Errorf("自分で切ったのに失敗になった: %v", h.rec.last().Cause)
	}
}

// 購読の応答待ちの間に切断する。実行中の購読は終わりまで待ち、後ろで待つ操作はやめる。
func TestDisconnectWhileSubscribing(t *testing.T) {
	h := newHarness(t)
	id, f := h.connected(t)
	gate := make(chan struct{})
	f.setGate("subscribe a 0", gate)
	sub := async(func() error { return h.Subscribe(id, "a", 0) })
	eventually(t, "購読の開始", func() bool { return f.called("subscribe a 0") })
	pub := async(func() error { return h.Publish(id, "b", "", 0, false) })
	time.Sleep(20 * time.Millisecond) // publish を順番待ちに入れる。
	disc := async(func() error { return h.Disconnect(id) })
	if err := await(t, pub); !isNotFound(err) {
		t.Errorf("待っていた publish: %v", err)
	}
	if f.called("disconnect") {
		t.Error("実行中の購読を待たずに切断した")
	}
	close(gate)
	must(t, await(t, sub))
	must(t, await(t, disc))
	if f.called("publish b") {
		t.Error("やめたはずの publish を送った")
	}
}

func TestSubscribeBeforeConnected(t *testing.T) {
	h := newHarness(t)
	gate := make(chan struct{})
	h.prepare(func(f *fakeClient) { f.gate["connect"] = gate })
	id := h.dial(t)
	must(t, h.Subscribe(id, "gone", 0))
	must(t, h.Subscribe(id, "a", 0))
	must(t, h.Subscribe(id, "b", 1))
	must(t, h.Subscribe(id, "a", 2))
	must(t, h.Unsubscribe(id, "gone"))
	close(gate)
	f := h.client(0)
	eventually(t, "購読", func() bool { return f.called("subscribe b 1") })
	if got, want := f.history(), []string{"connect", "subscribe a 2", "subscribe b 1"}; !slices.Equal(got, want) {
		t.Errorf("calls %v, want %v", got, want)
	}
}

// 再接続の張り直し中に購読を解除する。解除は張り直しの後に送られ、ブローカー側にも残らない。
func TestUnsubscribeWhileResubscribing(t *testing.T) {
	h := newHarness(t)
	id, f := h.connected(t)
	must(t, h.Subscribe(id, "a", 0))
	must(t, h.Subscribe(id, "b", 0))
	gate := make(chan struct{})
	f.setGate("subscribe a 0", gate)
	before := len(f.history())
	f.lose()
	f.reconnect()
	eventually(t, "張り直しの開始", func() bool { return len(f.history()) > before })
	unsub := async(func() error { return h.Unsubscribe(id, "b") })
	time.Sleep(20 * time.Millisecond)
	close(gate)
	must(t, await(t, unsub))
	last := h.rec.last()
	if len(last.Subscriptions) != 1 || last.Subscriptions[0].Topic != "a" {
		t.Errorf("subscriptions %v", last.Subscriptions)
	}
	// 最後に送ったのが解除なら、ブローカー側にも残らない。
	if calls := f.history(); calls[len(calls)-1] != "unsubscribe b" {
		t.Errorf("calls %v", calls)
	}
}

// 解除の応答待ちの間に再接続する。解除したものを張り直すと、ブローカー側にだけ購読が残る。
func TestReconnectWhileUnsubscribing(t *testing.T) {
	h := newHarness(t)
	id, f := h.connected(t)
	must(t, h.Subscribe(id, "a", 0))
	must(t, h.Subscribe(id, "b", 0))
	gate := make(chan struct{})
	f.setGate("unsubscribe a", gate)
	unsub := async(func() error { return h.Unsubscribe(id, "a") })
	eventually(t, "解除の開始", func() bool { return f.called("unsubscribe a") })
	f.lose()
	f.reconnect()
	before := len(f.history())
	close(gate)
	must(t, await(t, unsub))
	eventually(t, "b の張り直し", func() bool { return slices.Contains(f.history()[before:], "subscribe b 0") })
	if slices.Contains(f.history()[before:], "subscribe a 0") {
		t.Errorf("解除したものを張り直した: %v", f.history())
	}
}

// 張り直しの失敗。拒否は外し、接続が切れたための失敗は残して次の再接続に任せる。
func TestResubscribeFailure(t *testing.T) {
	h := newHarness(t)
	id, f := h.connected(t)
	must(t, h.Subscribe(id, "a", 0))
	must(t, h.Subscribe(id, "b", 0))
	f.setFail("subscribe a 0", domain.ErrSubscriptionRejected)
	f.lose()
	f.reconnect()
	eventually(t, "a が外れる", func() bool { return len(h.rec.last().Subscriptions) == 1 })
	if !errors.Is(h.rec.last().Cause, domain.ErrSubscriptionRejected) || !f.called("unsubscribe a") {
		t.Errorf("cause %v, calls %v", h.rec.last().Cause, f.history())
	}

	f.setFail("subscribe b 0", errors.New("not connected"))
	f.lose()
	before := len(f.history())
	f.onConnected() // つながったという通知の直後に、もう切れている。
	eventually(t, "張り直しの失敗", func() bool { return len(f.history()) > before })
	must(t, h.Unsubscribe(id, "none"))
	if last := h.rec.last(); len(last.Subscriptions) != 1 || last.State != Reconnecting {
		t.Errorf("last %+v", last)
	}
}

// 確立と切断の通知が逆の順で届いても、最後は実際の接続の状態になる。
func TestCallbacksOutOfOrder(t *testing.T) {
	h := newHarness(t)
	_, f := h.connected(t)
	f.onConnected()
	f.setConnected(false)
	f.onLost(errors.New("down"))
	f.onConnected() // 遅れて届いた、1 つ前の確立の通知。
	eventually(t, "通知", func() bool { return len(h.rec.all()) >= 5 })
	if got := h.rec.last().State; got != Reconnecting {
		t.Errorf("state %v, want Reconnecting", got)
	}
}

func TestUnsubscribeAckTimeoutRemovesSubscription(t *testing.T) {
	h := newHarness(t)
	id, f := h.connected(t)
	must(t, h.Subscribe(id, "a", 0))
	must(t, h.Subscribe(id, "b", 0))
	f.setFail("unsubscribe a", domain.ErrAckTimeout)
	f.setFail("unsubscribe b", errors.New("other"))
	if err := h.Unsubscribe(id, "a"); !errors.Is(err, domain.ErrAckTimeout) {
		t.Errorf("err %v", err)
	}
	if h.Unsubscribe(id, "b") == nil {
		t.Error("失敗が返らない")
	}
	if subs := h.rec.last().Subscriptions; len(subs) != 1 || subs[0].Topic != "b" {
		t.Errorf("subscriptions %v", subs)
	}
}

func TestMessagesKeepBytes(t *testing.T) {
	h := newHarness(t)
	id, f := h.connected(t)
	must(t, h.Subscribe(id, "a", 0))
	f.handler("a")("a", []byte{0xff, 0x00}, 1, true)
	got := h.rec.received()
	if len(got) != 1 || !slices.Equal(got[0].Payload, []byte{0xff, 0x00}) || got[0].ConnectionID != id {
		t.Errorf("messages %+v", got)
	}
}

func TestScan(t *testing.T) {
	h := newHarness(t)
	id, _ := h.connected(t)
	must(t, h.StartScan(id))
	must(t, h.StartScan(id)) // 2 回目は増やさない。
	scanner := h.client(1)
	if !strings.HasPrefix(scanner.config.ClientID, "wirexa-scan-") || !h.rec.last().Scanning {
		t.Errorf("client %q, last %+v", scanner.config.ClientID, h.rec.last())
	}
	scanner.handler("#")("x/y", nil, 0, false)
	if got := h.rec.scannedTopics(); !slices.Equal(got, []string{"x/y"}) {
		t.Errorf("topics %v", got)
	}
	scanner.lose()
	eventually(t, "スキャンの終了", func() bool { return !h.rec.last().Scanning })
	if h.rec.last().Cause == nil || h.rec.last().State != Connected {
		t.Errorf("last %+v", h.rec.last())
	}
	eventually(t, "スキャンの切断", func() bool { return scanner.called("disconnect") })
	must(t, h.StartScan(id))
	must(t, h.StopScan(id))
	if last := h.rec.last(); last.Scanning || last.Cause != nil {
		t.Errorf("last %+v", last)
	}
}

func TestScanStartFailure(t *testing.T) {
	h := newHarness(t)
	id, _ := h.connected(t)
	h.prepare(func(f *fakeClient) { f.fail["subscribe # 0"] = domain.ErrSubscriptionRejected })
	if err := h.StartScan(id); !errors.Is(err, domain.ErrSubscriptionRejected) {
		t.Errorf("err %v", err)
	}
	h.prepare(func(*fakeClient) {})
	must(t, h.StartScan(id))
}

// スキャンの開始中に、停止・切断・終了する。待っている 2 つの呼び出しがどちらも戻る。
func TestScanInterruptedWhileStarting(t *testing.T) {
	for name, interrupt := range map[string]func(h *harness, id string) error{
		"stop":       func(h *harness, id string) error { return h.StopScan(id) },
		"disconnect": func(h *harness, id string) error { return h.Disconnect(id) },
		"shutdown": func(h *harness, _ string) error {
			if !h.Shutdown(waitLimit) {
				return errors.New("timeout")
			}
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			id, _ := h.connected(t)
			h.prepare(func(f *fakeClient) { f.gate["connect"] = make(chan struct{}) })
			first := async(func() error { return h.StartScan(id) })
			eventually(t, "スキャンの接続", func() bool {
				h.mu.Lock()
				n := len(h.clients)
				h.mu.Unlock()
				return n == 2 && h.client(1).called("connect")
			})
			second := async(func() error { return h.StartScan(id) })
			time.Sleep(20 * time.Millisecond)
			must(t, interrupt(h, id))
			if await(t, first) == nil || await(t, second) == nil {
				t.Error("止めたのに成功した")
			}
		})
	}
}

// 接続の途中で終了する。
func TestShutdownWhileConnecting(t *testing.T) {
	h := newHarness(t)
	h.prepare(func(f *fakeClient) { f.gate["connect"] = make(chan struct{}) })
	h.dial(t)
	before := len(h.rec.all())
	if !h.Shutdown(waitLimit) {
		t.Fatal("終わらない")
	}
	if after := len(h.rec.all()); after > max(before, 1) {
		t.Errorf("終了処理の間に通知した: %v", h.rec.all())
	}
	if _, err := h.Connect(domain.ConnectionConfig{Broker: "tcp://localhost:1883"}); !errors.Is(err, cmn.ErrShuttingDown) {
		t.Errorf("err %v", err)
	}
}

// 戻らない操作があっても、終了処理は上限で抜ける。
func TestShutdownTimesOut(t *testing.T) {
	h := newHarness(t)
	id, f := h.connected(t)
	gate := make(chan struct{})
	f.setGate("publish a", gate)
	pub := async(func() error { return h.Publish(id, "a", "", 0, false) })
	eventually(t, "publish の開始", func() bool { return f.called("publish a") })
	if h.Shutdown(50 * time.Millisecond) {
		t.Error("終わっていないのに true")
	}
	close(gate)
	must(t, await(t, pub))
}

// 多数の操作を無秩序に重ねる。harness の後始末が、操作の重なりと切断漏れも確かめる。
func TestConcurrentOperations(t *testing.T) {
	for range 30 {
		h := newHarness(t)
		var wg sync.WaitGroup
		for range 4 {
			id := h.dial(t)
			for _, fn := range []func(){
				func() { _ = h.Subscribe(id, "a", 1) },
				func() { _ = h.Unsubscribe(id, "a") },
				func() { _ = h.Publish(id, "a", "x", 0, false) },
				func() { _ = h.StartScan(id) },
				func() { _ = h.StopScan(id) },
				func() { time.Sleep(time.Millisecond); _ = h.Disconnect(id) },
			} {
				wg.Go(fn)
			}
		}
		wg.Go(func() { time.Sleep(2 * time.Millisecond); h.Shutdown(waitLimit) })
		wg.Wait()
	}
}
