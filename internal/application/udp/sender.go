// Package udpapp は UDP ユースケース層を提供する。
package udpapp

import (
	"fmt"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/udp"
)

// Sender はパケットを送信する。
type Sender struct {
	socket domain.Socket
	logger cmn.Logger
}

// NewSender は Sender を生成する。
func NewSender(socket domain.Socket, logger cmn.Logger) *Sender {
	return &Sender{socket: socket, logger: logger}
}

// Send はパケットを送信し、送ったバイト数を返す。
func (s *Sender) Send(req *domain.SendRequest) (int, error) {
	data, err := req.Data()
	if err != nil {
		return 0, err
	}
	n, err := s.socket.Send(req.Host, req.Port, data)
	if err != nil {
		s.logger.Error("UDP send failed", "source", "udp", "host", req.Host, "port", req.Port, "error", err)
		return 0, fmt.Errorf("failed to send UDP packet: %w", err)
	}
	s.logger.Info("UDP packet sent", "source", "udp", "host", req.Host, "port", req.Port, "bytes", n)
	return n, nil
}
