package mqttui

import (
	"testing"
	"time"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/async"
)

func (x *screenTest) found(topics ...string) {
	for _, topic := range topics {
		x.conns.events.TopicFound("conn1", topic)
	}
	time.Sleep(async.Interval)
	x.Settle()
}

func TestTopics(t *testing.T) {
	connected(t, func(x *screenTest) {
		x.Want("No topics found")
		x.Click("Scan for topics")
		x.wantCalls("scan conn1")
		x.Want("Scanning…")
		x.found("s/1", "s/2", "s/1")
		x.Want("Broker topics (2)")
		x.wantDisabled("Subscribe to s/1", true) // もう購読している。
		x.Click("Subscribe to s/2")
		x.wantCalls("subscribe conn1 s/2 0")
		x.status(domain.StateConnected, nil, "s/1", "s/2")
		x.wantDisabled("Subscribe to s/2", true)

		x.Click("Stop scanning")
		x.found("late")
		x.Want("Broker topics (2)")
		x.WantNot("late")
		x.Click("Scan for topics") // 始め直すと、一覧は空から。
		x.Want("Broker topics (0)", "Scanning…")
		x.conns.scans <- errNetwork
		x.Settle()
		x.Want("Topic scan of Alpha stopped", "network down", "No topics found")

		x.Click("Scan for topics")
		x.status(domain.StateReconnecting, nil)
		x.Click("Stop scanning") // 切れている間でも止められる。
		x.wantDisabled("Scan for topics", true)
	}, "s/1")
}
