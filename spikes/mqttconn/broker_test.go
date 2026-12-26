package mqttconn

import (
	"errors"
	"slices"
	"testing"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	mqttinfra "github.com/f0reth/Wirexa/internal/infrastructure/mqtt"
)

// 本物の paho と組み込みのブローカーで、接続・受信・切断からの復帰・スキャン・終了を通す。
func TestWithRealBroker(t *testing.T) {
	server := mqtt.New(nil)
	must(t, server.AddHook(new(auth.AllowHook), nil))
	tcp := listeners.NewTCP(listeners.Config{ID: "t", Address: "127.0.0.1:0"})
	must(t, server.AddListener(tcp))
	must(t, server.Serve())
	t.Cleanup(func() { _ = server.Close() })

	rec := &recorder{}
	s := NewService(rec, mqttinfra.NewPahoClientFactory(mqttinfra.MQTTClientConfig{}))
	id, err := s.Connect(domain.ConnectionConfig{Broker: "tcp://" + tcp.Address(), ClientID: "spike"})
	must(t, err)
	must(t, s.Subscribe(id, "early/#", 1)) // 確立前に受け付けた購読。
	eventually(t, "接続", func() bool { return rec.last().State == Connected })
	must(t, s.Subscribe(id, "late", 0))

	publish := func(topic string) {
		t.Helper()
		must(t, s.Publish(id, topic, "x", 1, false))
		eventually(t, "受信 "+topic, func() bool {
			return slices.ContainsFunc(rec.received(), func(m Message) bool { return m.Topic == topic })
		})
	}
	publish("early/1")
	publish("late")

	must(t, s.StartScan(id))
	must(t, s.Publish(id, "elsewhere", "x", 0, false))
	eventually(t, "スキャン", func() bool { return slices.Contains(rec.scannedTopics(), "elsewhere") })
	must(t, s.StopScan(id))

	client, ok := server.Clients.Get("spike")
	if !ok {
		t.Fatal("ブローカーに接続がない")
	}
	client.Stop(errors.New("kicked"))
	eventually(t, "切断の通知", func() bool {
		return slices.ContainsFunc(rec.all(), func(s Status) bool { return s.State == Reconnecting && s.Cause != nil })
	})
	eventually(t, "再接続", func() bool { return rec.last().State == Connected })
	publish("early/2")

	start := time.Now()
	if !s.Shutdown(3 * time.Second) {
		t.Error("終了処理が 3 秒で終わらない")
	}
	t.Logf("終了処理 %v", time.Since(start))

	// 応答しない宛先への接続中に終了しても、上限で抜ける。
	s = NewService(&recorder{}, mqttinfra.NewPahoClientFactory(mqttinfra.MQTTClientConfig{}))
	_, err = s.Connect(domain.ConnectionConfig{Broker: "tcp://192.0.2.1:1883"})
	must(t, err)
	time.Sleep(100 * time.Millisecond)
	start = time.Now()
	// paho は始めた接続試行を中断できないので、終わらずに false で抜けてよい。
	finished := s.Shutdown(500 * time.Millisecond)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("上限で抜けない: %v", took)
	}
	t.Logf("接続の途中の終了 %v, 終わった: %t", time.Since(start), finished)
}
