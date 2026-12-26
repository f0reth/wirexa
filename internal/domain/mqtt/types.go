// Package mqttdomain は MQTT のドメイン型と規則、ポートを定義する。
package mqttdomain

import "time"

// ConnectionConfig は MQTT ブローカーへの接続設定を表す。
type ConnectionConfig struct {
	Broker   string
	ClientID string
	Username string
	Password string
	UseTLS   bool
}

// State は接続の状態。
type State int

// 接続の状態。Reconnecting は切れた後の自動再接続中。
const (
	StateConnecting State = iota
	StateConnected
	StateReconnecting
	StateClosing
	StateClosed
)

// ConnectionStatus は接続のスナップショット。受け取った側は、これだけで表示を作れる。
type ConnectionStatus struct {
	// Cause はこの変化を起こした失敗。失敗でなければ nil。次のスナップショットには残らない。
	Cause error
	ID    string
	// Subscriptions は購読した順。確立前に受け付け、確立したら購読するものも含む。
	Subscriptions []Subscription
	State         State
	// Scanning はトピックのスキャンが動いているかを表す。
	Scanning bool
}

// Subscription は購読中のトピックフィルター。
type Subscription struct {
	Topic string
	QoS   byte
}

// Message は受信した MQTT メッセージ。
type Message struct {
	Time         time.Time
	ConnectionID string
	Topic        string
	Payload      []byte
	QoS          byte
	Retained     bool
}
