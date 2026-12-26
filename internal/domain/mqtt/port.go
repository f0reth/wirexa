package mqttdomain

// Events は接続からの通知。どのメソッドも別の goroutine から呼ばれ、呼び出し元を待たせてはならない。
type Events interface {
	// ConnectionChanged は接続の状態が変わるたびに、接続ごとに変わった順で呼ばれる。
	ConnectionChanged(status ConnectionStatus)
	// MessageReceived は受信のたびに呼ばれる。切断した後にも届き得る。
	MessageReceived(message Message)
	// TopicFound はスキャンがメッセージを受けるたびに、そのトピックで呼ばれる。同じトピックで何度も呼ばれ、
	// スキャンの開始を知らせる前にも、止めた後にも届き得る。
	TopicFound(connectionID, topic string)
}
