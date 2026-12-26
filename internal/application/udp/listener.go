package udpapp

import (
	"bytes"
	"fmt"
	"sync"
	"time"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/udp"
)

// maxPacket は 1 つの UDP パケットの上限。
const maxPacket = 65535

// Listener はポートごとにパケットを待ち受ける。
type Listener struct {
	socket domain.Socket
	events domain.Events
	logger cmn.Logger
	conns  map[int]domain.Conn // 待ち受け中のポート
	mu     sync.Mutex
}

// NewListener は Listener を生成する。
func NewListener(socket domain.Socket, events domain.Events, logger cmn.Logger) *Listener {
	return &Listener{socket: socket, events: events, logger: logger, conns: make(map[int]domain.Conn)}
}

// Start は port での待ち受けを始める。
func (l *Listener) Start(port int, encoding domain.PayloadEncoding) error {
	if err := domain.ValidatePort(port); err != nil {
		return err
	}
	if err := encoding.Validate(); err != nil {
		return err
	}

	// 確認と登録の間に、同じポートの Start が割り込まないようにする。
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conns[port] != nil {
		return &cmn.ValidationError{Field: "port", Message: fmt.Sprintf("port %d is already listening", port)}
	}
	conn, err := l.socket.Listen(port)
	if err != nil {
		return fmt.Errorf("failed to listen on port %d: %w", port, err)
	}
	l.conns[port] = conn
	l.logger.Info("UDP listener started", "source", "udp", "port", port)
	go l.receive(port, conn, encoding)
	return nil
}

// Stop は port での待ち受けを止める。
func (l *Listener) Stop(port int) error {
	l.mu.Lock()
	conn := l.conns[port]
	delete(l.conns, port)
	l.mu.Unlock()
	if conn == nil {
		return &cmn.NotFoundError{Resource: "listener", ID: fmt.Sprint(port)}
	}
	l.logger.Info("UDP listener stopped", "source", "udp", "port", port)
	return conn.Close()
}

// StopAll はすべての待ち受けを止める。
func (l *Listener) StopAll() {
	l.mu.Lock()
	conns := l.conns
	l.conns = make(map[int]domain.Conn)
	l.mu.Unlock()
	for port, conn := range conns {
		if err := conn.Close(); err != nil {
			l.logger.Error("failed to close a UDP listener", "source", "udp", "port", port, "error", err)
		}
	}
}

// receive は conn が閉じるまでパケットを受け取る。
func (l *Listener) receive(port int, conn domain.Conn, encoding domain.PayloadEncoding) {
	buf := make([]byte, maxPacket)
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			l.finish(port, conn, err)
			return
		}
		l.events.Received(domain.Message{
			Time:       time.Now(),
			RemoteAddr: addr,
			Encoding:   encoding,
			Data:       bytes.Clone(buf[:n]),
		})
	}
}

// finish は読めなくなった conn を片付ける。Stop や StopAll で閉じたのでなければ、止まったことを知らせる。
func (l *Listener) finish(port int, conn domain.Conn, cause error) {
	l.mu.Lock()
	failed := l.conns[port] == conn // 止めてから始め直していれば、別の conn になっている。
	if failed {
		delete(l.conns, port)
	}
	l.mu.Unlock()
	if !failed {
		return
	}
	l.logger.Error("UDP listener failed", "source", "udp", "port", port, "error", cause)
	if err := conn.Close(); err != nil {
		l.logger.Error("failed to close a UDP listener", "source", "udp", "port", port, "error", err)
	}
	l.events.ListenFailed(port, cause)
}
