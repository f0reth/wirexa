//go:build integration

// Package integration は、本物のソケットやサーバーに対してサービスを直接呼ぶテストを提供する。
package integration

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	udpapp "github.com/f0reth/Wirexa/internal/application/udp"
	udpdomain "github.com/f0reth/Wirexa/internal/domain/udp"
	udpinfra "github.com/f0reth/Wirexa/internal/infrastructure/udp"
	"github.com/f0reth/Wirexa/internal/testutil"
)

// udpEvents は受信を記録する。ソケットを閉じたときのエラーが失敗として届けば、テストを失敗させる。
type udpEvents struct {
	t        *testing.T
	messages chan udpdomain.Message
}

func (e *udpEvents) Received(msg udpdomain.Message) { e.messages <- msg }

func (e *udpEvents) ListenFailed(port int, err error) {
	e.t.Errorf("port %d の待ち受けが止まった: %v", port, err)
}

func (e *udpEvents) receive() udpdomain.Message {
	e.t.Helper()
	select {
	case msg := <-e.messages:
		return msg
	case <-time.After(5 * time.Second):
		e.t.Fatal("パケットが届かない")
		panic("unreachable")
	}
}

func newUDP(t *testing.T) (*udpapp.Sender, *udpapp.Listener, *udpEvents) {
	t.Helper()
	events := &udpEvents{t: t, messages: make(chan udpdomain.Message, 256)}
	listener := udpapp.NewListener(udpinfra.NewSocket(), events, testutil.NoopLogger{})
	t.Cleanup(listener.StopAll)
	return udpapp.NewSender(udpinfra.NewSocket(), testutil.NoopLogger{}), listener, events
}

// freeUDPPort は空いているポートを返す。返した時点で閉じているので、使うまでに他のプロセスが取ることはあり得る。
func freeUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

func TestUDP_SendAndReceive(t *testing.T) {
	sender, listener, events := newUDP(t)
	port := freeUDPPort(t)
	if err := listener.Start(port, udpdomain.EncodingFixed); err != nil {
		t.Fatal(err)
	}
	large := strings.Repeat("x", 9000)
	tests := []struct {
		name string
		want string
		req  udpdomain.SendRequest
	}{
		{name: "text", req: udpdomain.SendRequest{Encoding: udpdomain.EncodingText, Payload: "こんにちは"}, want: "こんにちは"},
		{name: "json", req: udpdomain.SendRequest{Encoding: udpdomain.EncodingJSON, Payload: `{"a":1}`}, want: `{"a":1}`},
		{name: "empty", req: udpdomain.SendRequest{Encoding: udpdomain.EncodingText}},
		{name: "large", req: udpdomain.SendRequest{Encoding: udpdomain.EncodingText, Payload: large}, want: large},
		{name: "fixed", req: udpdomain.SendRequest{
			Encoding: udpdomain.EncodingFixed, Endianness: udpdomain.EndiannessBig,
			Fields: []udpdomain.Field{{Name: "id", Type: udpdomain.FieldTypeUint16, Value: "258"}},
		}, want: "\x01\x02"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.req.Host, tt.req.Port = "127.0.0.1", port
			n, err := sender.Send(&tt.req)
			if err != nil || n != len(tt.want) {
				t.Fatalf("Send() = %d %v, want %d", n, err, len(tt.want))
			}
			msg := events.receive()
			if string(msg.Data) != tt.want || msg.Encoding != udpdomain.EncodingFixed || !strings.HasPrefix(msg.RemoteAddr, "127.0.0.1:") {
				t.Errorf("message = %+v", msg)
			}
		})
	}
}

func TestUDP_PortInUse(t *testing.T) {
	_, listener, _ := newUDP(t)
	occupied, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	port := occupied.LocalAddr().(*net.UDPAddr).Port
	err = listener.Start(port, udpdomain.EncodingText)
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("failed to listen on port %d", port)) {
		t.Errorf("err = %v", err)
	}
	occupied.Close()
	if err := listener.Start(port, udpdomain.EncodingText); err != nil {
		t.Errorf("空いたポートで始められない: %v", err)
	}
}

// 受信しながら止めて始め直しても、ポートはすぐ空き、止めたことが失敗として届かない。
func TestUDP_RestartWhileReceiving(t *testing.T) {
	sender, listener, events := newUDP(t)
	port := freeUDPPort(t)
	req := udpdomain.SendRequest{Host: "127.0.0.1", Port: port, Encoding: udpdomain.EncodingText, Payload: "x"}
	for range 20 {
		if err := listener.Start(port, udpdomain.EncodingText); err != nil {
			t.Fatal(err)
		}
		if _, err := sender.Send(&req); err != nil {
			t.Fatal(err)
		}
		events.receive()
		var wg sync.WaitGroup
		wg.Go(func() {
			_, _ = sender.Send(&req) // 待ち受けが先に止まれば、失敗してもよい。
		})
		if err := listener.Stop(port); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		for len(events.messages) > 0 {
			<-events.messages
		}
	}
}

func TestUDP_UnresolvableHost(t *testing.T) {
	sender, _, _ := newUDP(t)
	req := udpdomain.SendRequest{Host: "does-not-exist.wirexa-test.invalid", Port: 5000, Encoding: udpdomain.EncodingText}
	if _, err := sender.Send(&req); err == nil {
		t.Error("解決できないホストへ送れた")
	}
}
