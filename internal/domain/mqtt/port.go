package mqttdomain

// Events は接続からの通知。どのメソッドも別の goroutine から呼ばれ、呼び出し元を待たせてはならない。
type Events interface {
	// ConnectionChanged は接続の状態が変わるたびに、接続ごとに変わった順で呼ばれる。
	ConnectionChanged(status ConnectionStatus)
}
