package udpapp

import (
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/udp"
	"github.com/f0reth/Wirexa/internal/testutil"
)

const wait = 5 * time.Second

type packet struct {
	err  error
	addr string
	data string
}

// fakeConn は packets に入れたものを順に返す。閉じると net.ErrClosed を返す。
type fakeConn struct {
	packets chan packet
	closed  chan struct{}
	once    sync.Once
}

func newConn() *fakeConn {
	return &fakeConn{packets: make(chan packet, 10), closed: make(chan struct{})}
}

func (c *fakeConn) ReadFrom(b []byte) (int, string, error) {
	select {
	case p := <-c.packets:
		return copy(b, p.data), p.addr, p.err
	case <-c.closed:
		return 0, "", net.ErrClosed
	}
}

func (c *fakeConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *fakeConn) isClosed() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

// fakeSocket は送信を記録し、Listen のたびに conns から 1 つずつ返す。
type fakeSocket struct {
	err     error
	conns   chan *fakeConn
	host    string
	data    string
	port    int
	listens atomic.Int32
}

func newSocket(conns ...*fakeConn) *fakeSocket {
	s := &fakeSocket{conns: make(chan *fakeConn, 32)}
	for _, c := range conns {
		s.conns <- c
	}
	return s
}

func (s *fakeSocket) Send(host string, port int, data []byte) (int, error) {
	s.host, s.port, s.data = host, port, string(data)
	return len(data), s.err
}

func (s *fakeSocket) Listen(int) (domain.Conn, error) {
	s.listens.Add(1)
	if s.err != nil {
		return nil, s.err
	}
	return <-s.conns, nil
}

type failure struct {
	err  error
	port int
}

type fakeEvents struct {
	messages chan domain.Message
	failures chan failure
}

func newEvents() *fakeEvents {
	return &fakeEvents{messages: make(chan domain.Message, 10), failures: make(chan failure, 10)}
}

func (e *fakeEvents) Received(msg domain.Message)      { e.messages <- msg }
func (e *fakeEvents) ListenFailed(port int, err error) { e.failures <- failure{port: port, err: err} }

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(wait):
		t.Fatal("届かない")
		panic("unreachable")
	}
}

func wantInvalid(t *testing.T, err error, field string) {
	t.Helper()
	if ve, ok := errors.AsType[*cmn.ValidationError](err); !ok || ve.Field != field {
		t.Errorf("err = %v, want ValidationError on %s", err, field)
	}
}

func TestSender(t *testing.T) {
	socket := newSocket()
	s := NewSender(socket, testutil.NoopLogger{})
	req := domain.SendRequest{Host: "192.0.2.10", Port: 40123, Encoding: domain.EncodingText, Payload: "hello"}
	if n, err := s.Send(&req); n != 5 || err != nil {
		t.Errorf("Send() = %d %v", n, err)
	}
	if socket.host != req.Host || socket.port != req.Port || socket.data != "hello" {
		t.Errorf("socket got %s:%d %q", socket.host, socket.port, socket.data)
	}

	socket.err = errors.New("network unreachable")
	if _, err := s.Send(&req); !errors.Is(err, socket.err) {
		t.Errorf("err = %v", err)
	}

	socket.data = ""
	req.Encoding, req.Payload = domain.EncodingJSON, "{"
	_, err := s.Send(&req)
	wantInvalid(t, err, "payload")
	if socket.data != "" {
		t.Error("不正な入力を送信した")
	}
}

func TestListener_Receives(t *testing.T) {
	conn, events := newConn(), newEvents()
	l := NewListener(newSocket(conn), events, testutil.NoopLogger{})
	defer l.StopAll()
	if err := l.Start(9000, domain.EncodingJSON); err != nil {
		t.Fatal(err)
	}
	conn.packets <- packet{addr: "127.0.0.1:1", data: "first"}
	conn.packets <- packet{addr: "127.0.0.1:2", data: "2nd"}
	first, second := receive(t, events.messages), receive(t, events.messages)
	// 読み取り用のバッファは使い回すので、先に届いた分が後の分で書き換わらないことも見る。
	if string(first.Data) != "first" || first.RemoteAddr != "127.0.0.1:1" || first.Encoding != domain.EncodingJSON || first.Time.IsZero() {
		t.Errorf("first = %+v", first)
	}
	if string(second.Data) != "2nd" || second.RemoteAddr != "127.0.0.1:2" {
		t.Errorf("second = %+v", second)
	}
}

func TestListener_StartRejects(t *testing.T) {
	socket := newSocket(newConn())
	l := NewListener(socket, newEvents(), testutil.NoopLogger{})
	defer l.StopAll()
	for _, port := range []int{0, -1, 65536} {
		wantInvalid(t, l.Start(port, domain.EncodingText), "port")
	}
	for _, encoding := range []domain.PayloadEncoding{"", "bogus", "TEXT"} {
		wantInvalid(t, l.Start(9000, encoding), "encoding")
	}
	if n := socket.listens.Load(); n != 0 {
		t.Errorf("不正な入力でソケットを %d 回開いた", n)
	}

	socket.err = errors.New("address already in use")
	if err := l.Start(9000, domain.EncodingText); !errors.Is(err, socket.err) {
		t.Errorf("err = %v", err)
	}
	socket.err = nil
	if err := l.Start(9000, domain.EncodingText); err != nil {
		t.Errorf("失敗した後に始められない: %v", err)
	}
}

func TestListener_StopAndRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, second, events := newConn(), newConn(), newEvents()
		l := NewListener(newSocket(first, second), events, testutil.NoopLogger{})
		if _, ok := errors.AsType[*cmn.NotFoundError](l.Stop(9000)); !ok {
			t.Error("待ち受けていないポートを止められた")
		}
		if err := l.Start(9000, domain.EncodingText); err != nil {
			t.Fatal(err)
		}
		if err := l.Stop(9000); err != nil || !first.isClosed() {
			t.Errorf("Stop() = %v, closed %t", err, first.isClosed())
		}
		if err := l.Start(9000, domain.EncodingText); err != nil {
			t.Fatal(err)
		}
		synctest.Wait() // 止めた側の goroutine が終わっても、始め直した側は動き続ける。
		second.packets <- packet{data: "x"}
		receive(t, events.messages)
		l.StopAll()
		synctest.Wait()
		if !second.isClosed() {
			t.Error("StopAll が閉じていない")
		}
		if len(events.failures) != 0 {
			t.Error("自分で止めたのに失敗として知らせた")
		}
	})
}

func TestListener_StopAll(t *testing.T) {
	a, b := newConn(), newConn()
	l := NewListener(newSocket(a, b), newEvents(), testutil.NoopLogger{})
	l.StopAll()
	for _, port := range []int{9001, 9002} {
		if err := l.Start(port, domain.EncodingText); err != nil {
			t.Fatal(err)
		}
	}
	l.StopAll()
	if !a.isClosed() || !b.isClosed() {
		t.Error("閉じていないソケットがある")
	}
}

// 読み取りの失敗で止まったら知らせ、同じポートで始め直せる。
func TestListener_ReportsFailure(t *testing.T) {
	broken, events := newConn(), newEvents()
	l := NewListener(newSocket(broken, newConn()), events, testutil.NoopLogger{})
	defer l.StopAll()
	if err := l.Start(9000, domain.EncodingText); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("network down")
	broken.packets <- packet{err: cause}
	if f := receive(t, events.failures); f.port != 9000 || !errors.Is(f.err, cause) {
		t.Errorf("failure = %+v", f)
	}
	if !broken.isClosed() {
		t.Error("ソケットを閉じていない")
	}
	if err := l.Start(9000, domain.EncodingText); err != nil {
		t.Errorf("始め直せない: %v", err)
	}
}

// 同じポートで並行に始めても、成功するのは 1 つだけで、ソケットも 1 回しか開かない。
func TestListener_ConcurrentStart(t *testing.T) {
	socket := newSocket(newConn())
	l := NewListener(socket, newEvents(), testutil.NoopLogger{})
	defer l.StopAll()
	var started atomic.Int32
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if err := l.Start(9000, domain.EncodingText); err == nil {
				started.Add(1)
			} else {
				wantInvalid(t, err, "port")
			}
		})
	}
	wg.Wait()
	if started.Load() != 1 || socket.listens.Load() != 1 {
		t.Errorf("started %d, listens %d", started.Load(), socket.listens.Load())
	}
}
