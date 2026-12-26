// Package mqttdomain は MQTT のドメイン型と規則、ポートを定義する。
package mqttdomain

// ConnectionConfig は MQTT ブローカーへの接続設定を表す。
type ConnectionConfig struct {
	Broker   string
	ClientID string
	Username string
	Password string
	UseTLS   bool
}
