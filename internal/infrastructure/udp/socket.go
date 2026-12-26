// Package udpinfra は UDP インフラストラクチャ層を提供する。
package udpinfra

import (
	"fmt"
	"net"
	"strconv"

	domain "github.com/f0reth/Wirexa/internal/domain/udp"
)

var _ domain.Socket = (*Socket)(nil)

// Socket は net パッケージを使った domain.Socket の実装。
type Socket struct{}

// NewSocket は Socket を生成する。
func NewSocket() *Socket {
	return &Socket{}
}

// Send は UDP パケットを指定ホスト・ポートへ送信する。
func (s *Socket) Send(host string, port int, data []byte) (int, error) {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := net.Dial("udp4", addr)
	if err != nil {
		return 0, fmt.Errorf("failed to connect: %w", err)
	}
	defer func() { _ = conn.Close() }() //nolint:errcheck // 後始末。失敗は無視してよい
	return conn.Write(data)
}

// Listen は指定ポートでリスニングを開始し、Conn を返す。
func (s *Socket) Listen(port int) (domain.Conn, error) {
	conn, err := net.ListenPacket("udp4", net.JoinHostPort("", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	return &netConn{conn: conn}, nil
}

// netConn は net.PacketConn を domain.Conn にアダプトする。
type netConn struct {
	conn net.PacketConn
}

func (c *netConn) ReadFrom(b []byte) (int, string, error) {
	n, addr, err := c.conn.ReadFrom(b)
	if err != nil {
		return 0, "", err
	}
	return n, addr.String(), nil
}

func (c *netConn) Close() error {
	return c.conn.Close()
}
