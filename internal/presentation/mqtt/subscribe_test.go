package mqttui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/uitest"
)

// connected は Alpha につないだ画面を操作する。
func connected(t *testing.T, test func(x *screenTest), topics ...string) {
	t.Helper()
	runScreen(t, twoProfiles(), func(x *screenTest) {
		x.Click("Alpha")
		x.Click("Connect")
		x.status(domain.StateConnected, nil, topics...)
		x.conns.calls = nil
		test(x)
	})
}

// receive は「トピック=ペイロード」のメッセージを順に届ける。
func (x *screenTest) receive(messages ...string) {
	for _, m := range messages {
		topic, payload, _ := strings.Cut(m, "=")
		x.conns.events.MessageReceived(domain.Message{
			Time: time.Now(), ConnectionID: fmt.Sprint("conn", x.conns.dialed), Topic: topic, Payload: []byte(payload), QoS: 1,
		})
	}
	time.Sleep(async.Interval)
	x.Settle()
}

func TestSubscribe_AddAndRemove(t *testing.T) {
	connected(t, func(x *screenTest) {
		x.Want("No subscriptions", "No messages yet")
		x.Choose("QoS", "QoS 2")
		x.Fill("Topic", " sensors/# ")
		x.Click("Subscribe to the topic")
		x.wantCalls("subscribe conn1 sensors/# 2")
		x.WantValue("Topic", "")
		x.status(domain.StateConnected, nil, "sensors/#")
		x.Want("sensors/#")

		x.Fill("Topic", "sensors/#") // 購読中のものは送らない。
		x.Key(0, ui.KeyEnter)
		x.wantCalls()
		x.WantValue("Topic", "")
		x.Key(0, ui.KeyEnter) // 空では送らない。
		x.wantCalls()

		x.conns.err = errors.New("invalid topic")
		x.Fill("Topic", "a#")
		x.Key(0, ui.KeyEnter)
		x.wantCalls("subscribe conn1 a# 2")
		x.Want("Failed to subscribe to a#", "invalid topic")
		x.WantValue("Topic", "a#")
		x.conns.err = nil

		x.Click("Unsubscribe sensors/#")
		x.wantCalls("unsubscribe conn1 sensors/#")
		x.status(domain.StateConnected, nil)
		x.Want("No subscriptions")
	})
}

func TestSubscribe_OnlyWhileConnected(t *testing.T) {
	connected(t, func(x *screenTest) {
		for _, state := range []domain.State{domain.StateReconnecting, domain.StateClosed} {
			x.status(state, nil, "kept")
			x.wantDisabled("Subscribe to the topic", true)
			x.Fill("Topic", "a")
			x.Key(0, ui.KeyEnter)
			x.wantCalls()
			x.WantValue("Topic", "a")
		}
		x.Click("Unsubscribe kept") // 切れた後でも、次に購読しないよう外せる。
		x.wantCalls()
		x.Want("No subscriptions")
	})
}

func TestMessages_DetailAndCopy(t *testing.T) {
	connected(t, func(x *screenTest) {
		x.receive(`sensors/temp={"temp":21.5}`, "bin/data=\xde\xad\xbe\xef", "text=<b>太字</b>\nline 2")
		x.Want("Messages (3)", "sensors/temp", `{"temp":21.5}`, "[binary 4 bytes]", "<b>太字</b> line 2")
		x.Want("Select a message to view details") // 届いただけでは選ばない。
		x.Click(`{"temp":21.5}`)
		x.WantNot("Select a message")
		x.Want("{\n  \"temp\": 21.5\n}", "QoS 1", "13 bytes")
		x.Click("Copy payload")
		x.Want("Copied")
		if got := x.Clipboard(); got != "{\n  \"temp\": 21.5\n}" {
			t.Errorf("clipboard %q", got)
		}
		x.Click("[binary 4 bytes]")
		x.Want("00000000  de ad be ef")
		x.Click("Copy payload")
		if got := x.Clipboard(); got != "deadbeef" {
			t.Errorf("clipboard %q", got)
		}
		x.Click("Clear")
		x.Want("No messages yet", "Select a message to view details", "Messages (0)")
	}, "#")
}

func TestMessages_MuteAndFilter(t *testing.T) {
	connected(t, func(x *screenTest) {
		x.receive("s/1=one", "alerts=fire", "s/2=two")
		x.Choose("Filter by topic", "s/+")
		x.Want("one", "two", "Messages (2)")
		x.WantNot("fire")
		x.Choose("Filter by topic", "All topics")
		x.Want("fire")
		x.Click("Mute s/+")
		x.receive("s/1=three", "alerts=smoke")
		x.Want("smoke")
		x.WantNot("three")
		x.Click("Unmute s/+")
		x.receive("s/1=four")
		x.Want("four")
		// ほかのブローカーに移ると、その購読と受信だけが見える。
		x.Click("Beta")
		x.WantNot("four", "alerts")
		x.Want("No subscriptions", "No messages yet")
		x.Click("Alpha")
		x.Want("four", "alerts")
	}, "s/+", "alerts")
}

func TestMessages_Auto(t *testing.T) {
	connected(t, func(x *screenTest) {
		detail := func(want string) {
			t.Helper()
			if e := x.sc.session("a").detail.Peek(); e == nil || string(e.Payload) != want {
				t.Errorf("詳細 %+v, want %s", e, want)
			}
		}
		x.receive("a=1")
		x.Click("Auto")
		x.Settle()
		detail("1")
		x.receive("a=2", "b=3")
		detail("3")
		x.Choose("Filter by topic", "a")
		detail("2")
		x.receive("b=4") // 絞り込みの外のものは選ばない。
		detail("2")
		x.receive("a=5")
		detail("5")
		x.Click("Auto")
		x.receive("a=6")
		detail("5")
		x.Want("6")
	}, "a", "b")
}

// 下を読んでいる間は、新着が来ても読んでいる行が動かない。
func TestMessages_KeepsPlaceWhileReading(t *testing.T) {
	connected(t, func(x *screenTest) {
		for i := range 40 {
			x.receive(fmt.Sprintf("a=m%d", i))
		}
		list := x.sc.session("a").list
		if first, _ := list.Visible(); first != 0 {
			t.Fatalf("最初の行 %d", first)
		}
		list.ScrollTo(20, 0)
		x.Settle()
		x.Advance(time.Second)
		before, _ := list.Visible()
		x.receive("a=new1", "a=new2")
		x.Advance(time.Second)
		if after, _ := list.Visible(); before == 0 || after != before+2 {
			t.Errorf("最初の行 %d → %d", before, after)
		}
	}, "a")
}

func TestPreview(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "a\n\tb": "a b", "\xff\x00": "[binary 2 bytes]",
		strings.Repeat("あ", 100): strings.Repeat("あ", maxPreview/3) + "…",
	} {
		if got := preview([]byte(in)); got != want {
			t.Errorf("preview(%q) = %q, want %q", in, got, want)
		}
	}
}

// ウィンドウを最小にしても、どの操作もはみ出さずに押せる。
func TestScreen_FitsSmallestWindow(t *testing.T) {
	connected(t, func(x *screenTest) {
		x.Resize(uitest.SmallestWidth, uitest.SmallestHeight)
		x.Settle()
		x.receive("a=1")
		x.Fill("Topic", "b")
		for _, name := range []string{"Subscribe to the topic", "Mute a", "Unsubscribe a", "Auto", "Copy payload", "Clear", "Scan for topics", "Stop scanning", "Disconnect"} {
			x.Click(name)
		}
	}, "a")
}
