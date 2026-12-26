// Package mqttapp は MQTT のアプリケーションサービスを提供する。
package mqttapp

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"time"
	"uuid"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
)

// Connections は複数の MQTT 接続を管理する。接続の状態は各 conn の goroutine が持ち、
// ここが持つのは ID から conn を引く表だけ。
type Connections struct {
	events  domain.Events
	logger  cmn.Logger
	factory domain.BrokerClientFactory
	conns   map[string]*conn
	wg      sync.WaitGroup
	mu      sync.Mutex
	closed  bool
}

// NewConnections は Connections を生成する。
func NewConnections(factory domain.BrokerClientFactory, events domain.Events, logger cmn.Logger) *Connections {
	return &Connections{events: events, logger: logger, factory: factory, conns: make(map[string]*conn)}
}

// Connect は接続を始めて ID を返す。つながったか失敗したかは ConnectionChanged で知らせる。
func (s *Connections) Connect(config domain.ConnectionConfig) (string, error) {
	if err := domain.ValidateBroker(config.Broker, config.UseTLS); err != nil {
		return "", err
	}
	id := uuid.New().String()
	if config.ClientID == "" {
		config.ClientID = "wirexa-" + id[:8]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", cmn.ErrShuttingDown
	}
	s.logger.Info("MQTT connecting", "source", "mqtt", "connection_id", id, "broker", config.Broker, "client_id", config.ClientID)
	c := newConn(id, config, s.factory, s.events, s.logger)
	s.conns[id] = c
	s.wg.Go(func() {
		c.run()
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.conns, id)
	})
	return id, nil
}

// Disconnect は接続を閉じ、閉じ終わるまで待つ。接続の途中なら試行を打ち切る。
func (s *Connections) Disconnect(id string) error {
	return s.call(id, func(c *conn, reply func(error)) {
		c.onClosed = append(c.onClosed, reply)
		c.close(nil)
	})
}

// Publish はメッセージを送る。
func (s *Connections) Publish(id, topic, payload string, qos byte, retain bool) error {
	if err := errors.Join(domain.ValidateTopicName(topic), domain.ValidateQoS(qos)); err != nil {
		return err
	}
	return s.call(id, func(c *conn, reply func(error)) { c.publish(topic, payload, qos, retain, reply) })
}

// Subscribe は購読する。購読中のトピックなら QoS を変える。接続の確立前なら、確立したときに購読する。
func (s *Connections) Subscribe(id, topic string, qos byte) error {
	if err := errors.Join(domain.ValidateTopicFilter(topic), domain.ValidateQoS(qos)); err != nil {
		return err
	}
	return s.call(id, func(c *conn, reply func(error)) { c.subscribe(topic, qos, reply) })
}

// Unsubscribe は購読を解除する。ブローカーの応答を確認できないとき (domain.ErrAckTimeout) は、
// エラーを返すが購読は外す。
func (s *Connections) Unsubscribe(id, topic string) error {
	if err := domain.ValidateTopicFilter(topic); err != nil {
		return err
	}
	return s.call(id, func(c *conn, reply func(error)) { c.unsubscribe(topic, reply) })
}

// StartScan はブローカーに流れているトピックのスキャンを始める。始まったか失敗したら戻る。
func (s *Connections) StartScan(id string) error {
	return s.call(id, func(c *conn, reply func(error)) { c.startScan(reply) })
}

// StopScan はスキャンを止める。スキャンしていなければ何もしない。
func (s *Connections) StopScan(id string) error {
	return s.call(id, func(c *conn, reply func(error)) {
		c.stopScan(errScanStopped)
		reply(nil)
	})
}

// call は接続 id の goroutine で fn を動かし、fn が reply を呼ぶまで待つ。閉じ始めた接続は「ない」として扱う。
func (s *Connections) call(id string, fn func(c *conn, reply func(error))) error {
	s.mu.Lock()
	c, ok := s.conns[id]
	s.mu.Unlock()
	if !ok {
		return notFound(id)
	}
	result := make(chan error, 1)
	reply := func(err error) { result <- err }
	posted := c.post(func() {
		if c.state >= domain.StateClosing {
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

func notFound(id string) error { return &cmn.NotFoundError{Resource: "connection", ID: id} }

// Shutdown は全接続を閉じ、終わるか timeout まで待つ。全部閉じられたら true を返す。
// 以後の Connect は失敗し、ConnectionChanged は呼ばれない。
func (s *Connections) Shutdown(timeout time.Duration) bool {
	s.mu.Lock()
	s.closed = true
	conns := slices.Collect(maps.Values(s.conns))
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
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}
