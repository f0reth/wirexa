// Package mqttconn は、接続ごとに 1 つの goroutine が状態を持つ MQTT の接続管理の試作 (S5)。
package mqttconn

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
)

// State は接続の状態。
type State int

// 接続の状態。Reconnecting は切れた後の自動再接続中。
const (
	Connecting State = iota
	Connected
	Reconnecting
	Closing
	Closed
)

// Status は接続のスナップショット。受け取った側はこれだけで表示を作れる。
type Status struct {
	// Cause はこの変化を起こした失敗。失敗でなければ nil。同じ失敗が次のスナップショットに残ることはない。
	Cause         error
	ID            string
	ProfileID     string
	Subscriptions []domain.SubscriptionInfo
	State         State
	Scanning      bool
}

// Message は受信した 1 件。
type Message struct {
	ConnectionID string
	Topic        string
	Payload      []byte
	QoS          byte
	Retained     bool
}

// Events はサービスからの通知。どのメソッドも、呼び出し元を待たせてはならない。
// Changed は接続ごとに変化した順で呼ばれる。Message と Topic は切断の後にも届き得る。
type Events interface {
	Changed(status Status)
	Message(message Message)
	Topic(connectionID, topic string)
}

// Service は複数の MQTT 接続を管理する。接続の状態は各 conn の goroutine が持ち、
// ここが持つのは ID から conn を引く表だけ。
type Service struct {
	events  Events
	factory domain.BrokerClientFactory
	conns   map[string]*conn
	wg      sync.WaitGroup
	mu      sync.Mutex
	closed  bool
}

// NewService は Service を作る。
func NewService(events Events, factory domain.BrokerClientFactory) *Service {
	return &Service{events: events, factory: factory, conns: make(map[string]*conn)}
}

// Connect は接続を始めて ID を返す。結果は Changed で届く。
func (s *Service) Connect(config domain.ConnectionConfig) (string, error) {
	if err := domain.ValidateBroker(config.Broker, config.UseTLS); err != nil {
		return "", err
	}
	id := uuid.NewString()
	if config.ClientID == "" {
		config.ClientID = "wirexa-" + id[:8]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", cmn.ErrShuttingDown
	}
	c := newConn(id, config, s.events, s.factory)
	s.conns[id] = c
	s.wg.Go(func() {
		c.run()
		s.mu.Lock()
		delete(s.conns, id)
		s.mu.Unlock()
	})
	return id, nil
}

// Disconnect は接続を閉じ、閉じ終わるまで待つ。
func (s *Service) Disconnect(id string) error {
	return s.call(id, func(c *conn, reply func(error)) {
		c.onClosed = append(c.onClosed, reply)
		c.close(nil)
	})
}

// Publish はメッセージを送る。
func (s *Service) Publish(id, topic, payload string, qos byte, retain bool) error {
	if err := domain.ValidateTopicName(topic); err != nil {
		return err
	}
	if err := domain.ValidateQoS(qos); err != nil {
		return err
	}
	return s.call(id, func(c *conn, reply func(error)) { c.publish(topic, payload, qos, retain, reply) })
}

// Subscribe は購読する。接続の確立前なら登録だけ行い、確立したときに購読する。
func (s *Service) Subscribe(id, topic string, qos byte) error {
	if err := domain.ValidateTopicFilter(topic); err != nil {
		return err
	}
	if err := domain.ValidateQoS(qos); err != nil {
		return err
	}
	return s.call(id, func(c *conn, reply func(error)) { c.subscribe(topic, qos, reply) })
}

// Unsubscribe は購読を解除する。
func (s *Service) Unsubscribe(id, topic string) error {
	if err := domain.ValidateTopicFilter(topic); err != nil {
		return err
	}
	return s.call(id, func(c *conn, reply func(error)) { c.unsubscribe(topic, reply) })
}

// StartScan はトピックのスキャンを始める。始まったか失敗したら返る。
func (s *Service) StartScan(id string) error {
	return s.call(id, func(c *conn, reply func(error)) { c.startScan(reply) })
}

// StopScan はスキャンを止める。スキャンしていなければ何もしない。
func (s *Service) StopScan(id string) error {
	return s.call(id, func(c *conn, reply func(error)) {
		c.stopScan(errScanStopped)
		reply(nil)
	})
}

// call は接続 id の goroutine で fn を動かし、fn が reply を呼ぶまで待つ。閉じ始めた接続は「ない」として扱う。
func (s *Service) call(id string, fn func(c *conn, reply func(error))) error {
	s.mu.Lock()
	c, ok := s.conns[id]
	s.mu.Unlock()
	if !ok {
		return notFound(id)
	}
	result := make(chan error, 1)
	reply := func(err error) { result <- err }
	posted := c.post(func() {
		if c.state >= Closing {
			reply(notFound(id))
			return
		}
		fn(c, reply)
	})
	if !posted {
		return notFound(id)
	}
	return <-result
}

func notFound(id string) error {
	return &cmn.NotFoundError{Resource: cmn.ResourceConnection, ID: id}
}

// Shutdown は全接続を閉じ、終わるか timeout まで待つ。全部閉じられたら true。
// 以後の Connect は失敗し、Changed は呼ばれない。
func (s *Service) Shutdown(timeout time.Duration) bool {
	s.mu.Lock()
	s.closed = true
	conns := make([]*conn, 0, len(s.conns))
	for _, c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		c.post(func() {
			c.silent = true
			c.close(nil)
		})
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}
