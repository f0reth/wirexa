//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	mqttapp "github.com/f0reth/Wirexa/internal/application/mqtt"
	mqttdomain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	mqttinfra "github.com/f0reth/Wirexa/internal/infrastructure/mqtt"
	"github.com/f0reth/Wirexa/internal/testutil"
)

const (
	mqttWait = 15 * time.Second
	// mqttQuiet は、何も届かないことを確かめるために待つ時間。
	mqttQuiet = 300 * time.Millisecond
	// mqttShutdown は app.go が終了を待つ上限と同じ値。
	mqttShutdown = 3 * time.Second
)

// mqttEvents は通知を記録する。
type mqttEvents struct {
	statuses []mqttdomain.ConnectionStatus
	messages []mqttdomain.Message
	topics   []string
	mu       sync.Mutex
}

func (e *mqttEvents) ConnectionChanged(s mqttdomain.ConnectionStatus) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.statuses = append(e.statuses, s)
}

func (e *mqttEvents) MessageReceived(m mqttdomain.Message) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.messages = append(e.messages, m)
}

func (e *mqttEvents) TopicFound(_, topic string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.topics = append(e.topics, topic)
}

// mqttTest は本物の通信を使う Connections と、その通知。
type mqttTest struct {
	*mqttapp.Connections
	mqttEvents
	t *testing.T
}

func newMQTT(t *testing.T) *mqttTest {
	t.Helper()
	t.Parallel()
	m := &mqttTest{t: t}
	m.Connections = mqttapp.NewConnections(mqttinfra.NewPahoClientFactory(mqttinfra.MQTTClientConfig{}), m, testutil.NoopLogger{})
	t.Cleanup(func() { m.Shutdown(mqttShutdown) })
	return m
}

func (m *mqttTest) must(err error) {
	m.t.Helper()
	if err != nil {
		m.t.Fatal(err)
	}
}

// waitFor は ok が true を返すまで待つ。ok は通知を読める。
func (m *mqttTest) waitFor(what string, ok func() bool) {
	m.t.Helper()
	for end := time.Now().Add(mqttWait); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		m.mu.Lock()
		done := func() bool { defer m.mu.Unlock(); return ok() }()
		if done {
			return
		}
	}
	m.t.Fatalf("待っても起きない: %s", what)
}

func (m *mqttTest) last(id string) mqttdomain.ConnectionStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastLocked(id)
}

func (m *mqttTest) lastLocked(id string) mqttdomain.ConnectionStatus {
	for _, s := range slices.Backward(m.statuses) {
		if s.ID == id {
			return s
		}
	}
	return mqttdomain.ConnectionStatus{}
}

func (m *mqttTest) waitState(id string, state mqttdomain.State) {
	m.t.Helper()
	m.waitFor(fmt.Sprintf("状態 %d への変化", state), func() bool {
		s := m.lastLocked(id)
		if s.State == mqttdomain.StateClosed && state != s.State {
			m.t.Fatalf("接続が閉じた: %v", s.Cause)
		}
		return s.ID == id && s.State == state
	})
}

func (m *mqttTest) dial(url string) string {
	m.t.Helper()
	id, err := m.Connect(mqttdomain.ConnectionConfig{Broker: url})
	m.must(err)
	m.waitState(id, mqttdomain.StateConnected)
	return id
}

// wantPayloads は、ここまでに届いたメッセージが want だけであることを、少し待って確かめる。
func (m *mqttTest) wantPayloads(want ...string) {
	m.t.Helper()
	m.waitFor("受信", func() bool { return len(m.messages) >= len(want) })
	time.Sleep(mqttQuiet)
	m.mu.Lock()
	defer m.mu.Unlock()
	var got []string
	for i := range m.messages {
		got = append(got, string(m.messages[i].Payload))
	}
	if !slices.Equal(got, want) {
		m.t.Errorf("payloads %q, want %q", got, want)
	}
}

// freeTCPAddr は空いているアドレスを返す。返した時点で閉じているので、使うまでに他が取ることはあり得る。
func freeTCPAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// broker はテスト専用のブローカー。
type broker struct {
	*mqtt.Server
	tcp   string // tcp:// の URL
	close func()
}

// startBroker はブローカーを addr で起動する。hook が nil なら全てを許可する。
func startBroker(t *testing.T, addr string, hook mqtt.Hook, extra ...listeners.Listener) *broker {
	t.Helper()
	server := mqtt.New(&mqtt.Options{InlineClient: true})
	if hook == nil {
		hook = new(auth.AllowHook)
	}
	tcp := listeners.NewTCP(listeners.Config{ID: "tcp", Address: addr})
	err := errors.Join(server.AddHook(hook, nil), server.AddListener(tcp))
	for _, l := range extra {
		err = errors.Join(err, server.AddListener(l))
	}
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve() }()
	// Close は 2 回目で panic する。
	stop := sync.OnceFunc(func() { _ = server.Close() })
	t.Cleanup(stop)
	return &broker{Server: server, tcp: "tcp://" + tcp.Address(), close: stop}
}

// restart は同じアドレスで、空のブローカーを起動し直す。
func (b *broker) restart(t *testing.T, hook mqtt.Hook) *broker {
	t.Helper()
	return startBroker(t, strings.TrimPrefix(b.tcp, "tcp://"), hook)
}

func (b *broker) subscriptions() int64 { return atomic.LoadInt64(&b.Info.Subscriptions) }

// testHook は決めた認証情報だけを通し、filter の購読と発行だけを拒否する。
type testHook struct {
	mqtt.HookBase
	clientID, username, password, filter string
}

func (h *testHook) ID() string { return "test" }

func (h *testHook) Provides(b byte) bool {
	return b == mqtt.OnConnectAuthenticate || b == mqtt.OnACLCheck
}

func (h *testHook) OnConnectAuthenticate(_ *mqtt.Client, pk packets.Packet) bool {
	return h.username == "" || (pk.Connect.ClientIdentifier == h.clientID &&
		string(pk.Connect.Username) == h.username && string(pk.Connect.Password) == h.password)
}

func (h *testHook) OnACLCheck(_ *mqtt.Client, topic string, _ bool) bool { return topic != h.filter }

func TestMQTT_PublishSubscribe(t *testing.T) {
	m := newMQTT(t)
	ws := freeTCPAddr(t)
	b := startBroker(t, "127.0.0.1:0", nil, listeners.NewWebsocket(listeners.Config{ID: "ws", Address: ws}))
	m.waitFor("WebSocket の待ち受け", func() bool { // TCP と違い、Serve の中で始まる。
		conn, err := net.Dial("tcp", ws)
		return err == nil && conn.Close() == nil
	})
	// スキームを省いたアドレスは tcp:// として扱う。
	receiver, sender := m.dial("ws://"+ws), m.dial(strings.TrimPrefix(b.tcp, "tcp://"))
	m.must(m.Subscribe(receiver, "a/+", 2))
	for _, qos := range []byte{0, 1, 2} {
		m.must(m.Publish(sender, "a/b", string([]byte{0xff, '0' + qos}), qos, false))
	}
	m.must(m.Publish(sender, "other", "x", 1, false))
	m.wantPayloads("\xff0", "\xff1", "\xff2")
	for i := range m.messages {
		if got := m.messages[i]; got.ConnectionID != receiver || got.Topic != "a/b" || got.QoS != byte(i) {
			t.Errorf("message %+v", got)
		}
	}

	m.must(m.Unsubscribe(receiver, "a/+"))
	m.must(m.Publish(sender, "a/b", "after", 1, false))
	m.must(m.Publish(sender, "kept", "retained", 1, true))
	m.must(m.Subscribe(receiver, "kept", 0))
	m.wantPayloads("\xff0", "\xff1", "\xff2", "retained")
	if !m.messages[3].Retained {
		t.Error("保持されたメッセージと分からない")
	}

	m.must(m.Disconnect(receiver))
	m.waitFor("ブローカー側の切断", func() bool { return atomic.LoadInt64(&b.Info.ClientsConnected) == 1 })
}

func TestMQTT_Credentials(t *testing.T) {
	m := newMQTT(t)
	b := startBroker(t, "127.0.0.1:0", &testHook{clientID: "me", username: "user", password: "secret"})
	config := mqttdomain.ConnectionConfig{Broker: b.tcp, ClientID: "me", Username: "user", Password: "secret"}
	id, err := m.Connect(config)
	m.must(err)
	m.waitState(id, mqttdomain.StateConnected)
	config.Password = "wrong"
	id, err = m.Connect(config)
	m.must(err)
	m.waitState(id, mqttdomain.StateClosed)
	if m.last(id).Cause == nil {
		t.Error("拒否された理由がない")
	}
}

// つながらない宛先は、つながったと知らせずに失敗する。
func TestMQTT_ConnectFailure(t *testing.T) {
	m := newMQTT(t)
	untrusted := httptest.NewTLSServer(nil)
	t.Cleanup(untrusted.Close)
	for name, config := range map[string]mqttdomain.ConnectionConfig{
		"閉じたポート":    {Broker: "tcp://" + freeTCPAddr(t)},
		"信頼できない証明書": {Broker: "tcp://" + untrusted.Listener.Addr().String(), UseTLS: true},
		"未対応のスキーム":  {Broker: "http://127.0.0.1:1"},
		"読めない URL":  {Broker: "tcp://[::1"},
	} {
		id, err := m.Connect(config)
		m.must(err)
		m.waitState(id, mqttdomain.StateClosed)
		m.mu.Lock()
		for _, s := range m.statuses {
			if s.ID == id && s.State == mqttdomain.StateConnected {
				t.Errorf("%s: つながったと知らせた", name)
			}
		}
		m.mu.Unlock()
		cause := m.last(id).Cause
		if cause == nil || (config.UseTLS && !strings.Contains(cause.Error(), "certificate")) {
			t.Errorf("%s: cause %v", name, cause)
		}
	}
}

func TestMQTT_Reconnect(t *testing.T) {
	m := newMQTT(t)
	b := startBroker(t, "127.0.0.1:0", nil)
	id := m.dial(b.tcp)
	m.must(m.Subscribe(id, "kept", 1))
	m.must(m.Subscribe(id, "denied", 1))
	scan := make(chan error, 1)
	go func() { scan <- m.Scan(t.Context(), id) }()
	m.waitFor("スキャンの開始", func() bool { return b.subscriptions() == 3 })

	b.close()
	m.waitState(id, mqttdomain.StateReconnecting)
	if <-scan == nil {
		t.Error("切れたスキャンが失敗にならない")
	}
	// 切れている間の発行は、すぐ失敗し、後から届くこともない。保持を付けて、届いていれば分かるようにする。
	start := time.Now()
	for _, qos := range []byte{0, 1} {
		if m.Publish(id, "kept", "while down", qos, true) == nil {
			t.Errorf("QoS %d: 切れているのに送れた", qos)
		}
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("失敗するまでに %v かかった", elapsed)
	}

	restarted := b.restart(t, &testHook{filter: "denied"})
	m.waitFor("拒否された購読が外れる", func() bool { return len(m.lastLocked(id).Subscriptions) == 1 })
	last := m.last(id)
	if last.State != mqttdomain.StateConnected || last.Subscriptions[0].Topic != "kept" || !errors.Is(last.Cause, mqttdomain.ErrSubscriptionRejected) {
		t.Errorf("last %+v", last)
	}
	m.must(restarted.Publish("kept", []byte("after"), false, 1))
	m.wantPayloads("after")
	if n := atomic.LoadInt64(&restarted.Info.ClientsConnected); n != 1 {
		t.Errorf("%d 本つながっている。スキャンの接続が残った", n)
	}
}

func TestMQTT_SubscribeBeforeConnected(t *testing.T) {
	m := newMQTT(t)
	b := startBroker(t, "127.0.0.1:0", nil)
	id, err := m.Connect(mqttdomain.ConnectionConfig{Broker: b.tcp})
	m.must(err)
	m.must(m.Subscribe(id, "early", 1))
	m.waitFor("購読", func() bool { return b.subscriptions() == 1 })
	m.must(b.Publish("early", []byte("x"), false, 1))
	m.wantPayloads("x")
}

func TestMQTT_Scan(t *testing.T) {
	m := newMQTT(t)
	b := startBroker(t, "127.0.0.1:0", nil)
	id := m.dial(b.tcp)
	m.must(b.Publish("kept", []byte("x"), true, 0))
	ctx, stop := context.WithCancel(t.Context())
	scan := make(chan error, 1)
	go func() { scan <- m.Scan(ctx, id) }()
	m.waitFor("スキャンの開始", func() bool { return b.subscriptions() == 1 })
	m.must(m.Publish(id, "found", "x", 0, false))
	m.waitFor("トピック", func() bool { return slices.Contains(m.topics, "kept") && slices.Contains(m.topics, "found") })
	stop()
	m.must(<-scan)
	m.waitFor("スキャン用の接続の切断", func() bool { return atomic.LoadInt64(&b.Info.ClientsConnected) == 1 })
	m.must(m.Publish(id, "late", "x", 0, false))
	m.wantPayloads() // スキャンは受信として扱わない。
	if slices.Contains(m.topics, "late") {
		t.Errorf("topics %v", m.topics)
	}
}

// 重なる購読があっても、ブローカーが送った 1 件は 1 回だけ届く。
func TestMQTT_OverlappingSubscriptions(t *testing.T) {
	m := newMQTT(t)
	b := startBroker(t, "127.0.0.1:0", nil)
	id := m.dial(b.tcp)
	for _, filter := range []string{"#", "a/#", "a/b"} {
		m.must(m.Subscribe(id, filter, 1))
	}
	m.must(m.Publish(id, "a/b", "1", 1, false))
	m.must(m.Unsubscribe(id, "#"))
	m.must(m.Publish(id, "a/b", "2", 1, false))
	m.must(m.Publish(id, "other", "3", 1, false))
	m.wantPayloads("1", "2")
}

// 重なる購読ごとに送るブローカーでも、スキャンのせいで受信が増えない。自分で重ねた購読の分は、送られたまま出す。
func TestMQTT_DuplicatingBroker(t *testing.T) {
	m := newMQTT(t)
	b := testutil.StartDuplicatingBroker(t)
	id := m.dial(b.URL())
	m.must(m.Subscribe(id, "a", 0))
	go func() { _ = m.Scan(t.Context(), id) }()
	m.waitFor("スキャンの開始", func() bool { return b.Subscriptions() == 2 })
	m.must(m.Publish(id, "a", "1", 0, false))
	m.wantPayloads("1")
	m.must(m.Subscribe(id, "#", 0))
	m.must(m.Publish(id, "a", "2", 0, false))
	m.wantPayloads("1", "2", "2")
}

// 接続試行の途中でも受信の途中でも、終了は上限内に済み、その後は状態を知らせない。
func TestMQTT_Shutdown(t *testing.T) {
	m := newMQTT(t)
	b := startBroker(t, "127.0.0.1:0", nil)
	m.must(m.Subscribe(m.dial(b.tcp), "tick", 0))
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
				_ = b.Publish("tick", []byte("x"), false, 0)
			}
		}
	})
	t.Cleanup(func() { close(stop); wg.Wait() })
	m.waitFor("受信", func() bool { return len(m.messages) > 0 })

	// 接続を受け付けるだけで応答しない宛先。
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	m.must(err)
	t.Cleanup(func() { _ = silent.Close() })
	_, err = m.Connect(mqttdomain.ConnectionConfig{Broker: "tcp://" + silent.Addr().String()})
	m.must(err)
	conn, err := silent.Accept()
	m.must(err)
	t.Cleanup(func() { _ = conn.Close() })

	m.mu.Lock()
	statuses := len(m.statuses)
	m.mu.Unlock()
	start := time.Now()
	m.Shutdown(mqttShutdown) // 応答待ちは打ち切れないので、上限で抜けることがある。
	if elapsed := time.Since(start); elapsed > mqttShutdown+time.Second {
		t.Errorf("%v かかった", elapsed)
	}
	m.waitFor("ブローカー側の切断", func() bool { return atomic.LoadInt64(&b.Info.ClientsConnected) == 0 })
	if len(m.statuses) != statuses {
		t.Errorf("終了した後に知らせた: %+v", m.statuses[statuses:])
	}
}

// 同じ接続から並行に発行しても、すべて届く。
func TestMQTT_ConcurrentPublish(t *testing.T) {
	m := newMQTT(t)
	b := startBroker(t, "127.0.0.1:0", nil)
	id := m.dial(b.tcp)
	m.must(m.Subscribe(id, "many", 1))
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if err := m.Publish(id, "many", "x", 1, false); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	m.waitFor("50 件の受信", func() bool { return len(m.messages) == 50 })
}
