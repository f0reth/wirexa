package udpui

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/udp"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/uitest"
)

// fakeUDP は送信と待ち受けの呼び出しを記録する。block があれば、閉じるまで処理を終えない。
type fakeUDP struct {
	err    error
	block  chan struct{}
	events domain.Events
	sent   []domain.SendRequest
	calls  []string
}

func (f *fakeUDP) finish() error {
	if f.block != nil {
		<-f.block
	}
	return f.err
}

func (f *fakeUDP) Send(req *domain.SendRequest) (int, error) {
	f.sent = append(f.sent, *req)
	return len(req.Payload), f.finish()
}

func (f *fakeUDP) Start(port int, encoding domain.PayloadEncoding) error {
	f.calls = append(f.calls, fmt.Sprintf("start %d %s", port, encoding))
	return f.finish()
}

func (f *fakeUDP) Stop(port int) error {
	f.calls = append(f.calls, fmt.Sprintf("stop %d", port))
	return f.finish()
}

// screenTest は synctest の中で画面を操作する。
type screenTest struct {
	*uitest.Tester
	udp     *fakeUDP
	targets *fakeTargets
}

func run(t *testing.T, test func(x *screenTest)) {
	t.Helper()
	runWith(t, &fakeTargets{}, test)
}

// runWith は、保存した送信先が targets にある画面を操作する。
func runWith(t *testing.T, targets *fakeTargets, test func(x *screenTest)) {
	t.Helper()
	uitest.Run(t, func(*testing.T) (sidebar, main func(), body func(x *uitest.Tester)) {
		udp := &fakeUDP{}
		sc := New(udp, func(events domain.Events) Listener { udp.events = events; return udp }, targets, async.Go{}, async.Go{})
		return sc.Sidebar, sc.Main, func(x *uitest.Tester) { test(&screenTest{x, udp, targets}) }
	})
}

func (x *screenTest) wantSent(want ...domain.SendRequest) {
	x.T.Helper()
	if !reflect.DeepEqual(x.udp.sent, want) {
		x.T.Errorf("sent %+v\nwant %+v", x.udp.sent, want)
	}
}

func TestSend_TextAndJSONKeepSeparatePayloads(t *testing.T) {
	run(t, func(x *screenTest) {
		x.Fill("Host", "192.168.0.10")
		x.Fill("Port", " 5000 ")
		x.Fill("Payload", "hello")
		x.Click("json")
		x.WantValue("Payload", "")
		x.Fill("Payload", `{"a": 1}`)
		x.Click("fixed")
		if _, ok := x.AccessNamed("Payload"); ok {
			t.Error("fixed でペイロード欄が残っている")
		}
		x.Click("text")
		x.WantValue("Payload", "hello")
		x.Click("Send Packet")
		x.Want("Sent 5 bytes to 192.168.0.10:5000")
		x.Click("json")
		x.Click("Send Packet")
		req := domain.SendRequest{Host: "192.168.0.10", Port: 5000, Endianness: domain.EndiannessBig}
		text, json := req, req
		text.Encoding, text.Payload = domain.EncodingText, "hello"
		json.Encoding, json.Payload = domain.EncodingJSON, `{"a": 1}`
		x.wantSent(text, json)
	})
}

func TestSend_FixedFields(t *testing.T) {
	run(t, func(x *screenTest) {
		x.Fill("Host", "h")
		x.Fill("Port", "1")
		x.Click("fixed")
		x.Want("Total: 0 bytes")
		for range 3 {
			x.Click("Add Field")
		}
		x.Want("Total: 3 bytes")
		x.Fill("Field 1 name", "id")
		x.Choose("Field 1 type", "uint16")
		x.Fill("Field 1 value", "258")
		x.Fill("Field 2 length", "4")
		x.Fill("Field 2 value", "ab")
		x.Choose("Field 3 type", "bytes")
		x.Fill("Field 3 length", "2")
		x.Fill("Field 3 value", "0a0b")
		x.Choose("Byte order", "little-endian")
		x.Want("Total: 8 bytes")
		x.Click("Delete field 2")
		x.Want("Total: 4 bytes")
		x.WantValue("Field 2 value", "0a0b") // 後ろの項目が繰り上がる。
		x.Click("Send Packet")
		x.wantSent(domain.SendRequest{
			Host: "h", Port: 1, Encoding: domain.EncodingFixed, Endianness: domain.EndiannessLittle,
			Fields: []domain.Field{
				{Name: "id", Type: domain.FieldTypeUint16, Value: "258", Length: 1},
				{Type: domain.FieldTypeBytes, Value: "0a0b", Length: 2},
			},
		})
	})
}

func TestSend_ShowsFieldProblems(t *testing.T) {
	run(t, func(x *screenTest) {
		x.Click("fixed")
		x.Click("Add Field")
		check := func(value, badge string, invalid bool) {
			t.Helper()
			x.Fill("Field 1 value", value)
			x.Want(badge)
			if got := x.Access("Field 1 value").Invalid; got != invalid {
				t.Errorf("%q: Invalid = %t", value, got)
			}
		}
		check("", "0/1", false)
		check("hello", "5/1", true)
		x.Fill("Field 1 length", "8")
		check("hello", "5/8", false)
		check("あ", "non-ASCII", true)
		x.Choose("Field 1 type", "uint16")
		if _, ok := x.AccessNamed("Field 1 length"); ok {
			t.Error("数値型に長さ欄がある")
		}
		check("", "2 bytes", false)
		check("65535", "2 bytes", false)
		check("65536", "out of range", true)
		check("abc", "invalid number", true)
		x.Choose("Field 1 type", "bytes")
		check("0a 1", "invalid hex", true)
		check("0a 1b", "2/8", false)
	})
}

func TestSend_BusyAndFailure(t *testing.T) {
	run(t, func(x *screenTest) {
		x.udp.block = make(chan struct{})
		x.udp.err = errors.New("invalid payload: invalid JSON")
		x.Fill("Host", "h")
		x.Fill("Payload", "{")
		x.Click("Send Packet")
		x.Want("Sending...")
		if !x.Access("Sending...").Disabled {
			t.Error("送信中に押せる")
		}
		x.Click("Host")
		x.Key(0, ui.KeyEnter)
		x.Settle()
		if len(x.udp.sent) != 1 {
			t.Errorf("送信中に %d 回送った", len(x.udp.sent))
		}
		close(x.udp.block)
		x.Settle()
		x.Want("Send Packet", "Failed to send packet", "invalid payload: invalid JSON")
		x.WantNot("Sent ")
		x.WantValue("Payload", "{")
		x.Key(0, ui.KeyEnter) // 直して、Enter でも送り直せる。
		x.Settle()
		if len(x.udp.sent) != 2 {
			t.Errorf("送信 %d 回", len(x.udp.sent))
		}
	})
}

// listening は port で待ち受けを始めた画面にする。
func (x *screenTest) listening(port string) {
	x.T.Helper()
	x.Click("Listen")
	x.Fill("Port", port)
	x.Click("Start Listening")
	x.Want("Listening :" + port + " (text)")
}

func TestListen_StartAndStop(t *testing.T) {
	run(t, func(x *screenTest) {
		x.Click("Listen")
		x.Fill("Port", "9100")
		x.Click("json")
		x.udp.block = make(chan struct{})
		x.Click("Start Listening")
		x.Want("Starting...")
		close(x.udp.block)
		x.Settle()
		x.Want("Listening :9100 (json)")
		if !x.Access("Start Listening").Disabled {
			t.Error("待ち受け中に始められる")
		}
		// 別のタブを見ている間も続く。
		x.Click("Send")
		x.Click("Listen")
		x.Want("Listening :9100 (json)")
		x.Click("Stop")
		x.WantNot("Listening :9100")
		if x.Access("Start Listening").Disabled {
			t.Error("止めた後に始められない")
		}
		if want := []string{"start 9100 json", "stop 9100"}; !reflect.DeepEqual(x.udp.calls, want) {
			t.Errorf("calls %q", x.udp.calls)
		}
	})
}

func TestListen_StartFailureStaysInForm(t *testing.T) {
	run(t, func(x *screenTest) {
		x.udp.err = errors.New("invalid port: must be 1-65535")
		x.Click("Listen")
		x.Click("Start Listening")
		x.Want("Failed to start listening", "invalid port: must be 1-65535")
		x.Advance(20 * time.Second)
		x.WantNot("Failed to start listening")
		x.Want("invalid port: must be 1-65535")
		x.udp.err = nil
		x.Click("Start Listening")
		x.WantNot("invalid port")
		if want := []string{"start 0 text", "start 0 text"}; !reflect.DeepEqual(x.udp.calls, want) {
			t.Errorf("calls %q", x.udp.calls)
		}
	})
}

func TestListen_StopsByItself(t *testing.T) {
	run(t, func(x *screenTest) {
		x.listening("9100")
		x.udp.events.ListenFailed(9100, errors.New("network down"))
		time.Sleep(async.Interval)
		x.Settle()
		x.Want("Stopped listening on port 9100", "network down")
		x.WantNot("Listening :9100")

		// 止まったのと同時に Stop を押しても、2 重に失敗を知らせない。
		x.udp.err = nil
		x.Click("Start Listening")
		x.Want("Listening :9100")
		x.udp.err = &cmn.NotFoundError{Resource: "listener", ID: "9100"}
		x.Click("Stop")
		x.WantNot("Listening :9100", "Failed to stop listening")
	})
}

func (x *screenTest) receive(payloads ...string) {
	for _, p := range payloads {
		x.udp.events.Received(domain.Message{Time: time.Now(), RemoteAddr: "127.0.0.1:50000", Encoding: domain.EncodingText, Data: []byte(p)})
	}
	time.Sleep(async.Interval)
	x.Settle()
}

func TestListen_HistoryIsCapped(t *testing.T) {
	run(t, func(x *screenTest) {
		x.listening("9100")
		x.Want("Received (0)")
		x.receive("a", "b")
		x.Want("Received (2)")
		x.receive(strings.Split(strings.Repeat("x,", maxQueued+9), ",")...)
		x.Want(fmt.Sprintf("Received (%d), 10 dropped", maxHistory))
	})
}

func (x *screenTest) top(text string) float32 {
	x.T.Helper()
	box, ok := x.Find(text)
	if !ok {
		x.T.Fatalf("%q が見えない: %q", text, x.Texts())
	}
	return box.Y
}

func TestListen_NewestFirstAndClear(t *testing.T) {
	run(t, func(x *screenTest) {
		x.listening("9100")
		x.Want("No messages received yet")
		x.receive("first", "second")
		x.receive("third")
		x.WantNot("No messages received yet")
		x.Want("127.0.0.1:50000", "5 bytes")
		if a, b, c := x.top("third"), x.top("second"), x.top("first"); a >= b || b >= c {
			t.Errorf("新しい順でない: %v %v %v", a, b, c)
		}
		x.Click("Clear")
		x.Want("Received (0)", "No messages received yet", "Listening :9100 (text)")
		x.receive("after")
		x.Want("Received (1)", "after")
	})
}

// 上端では新着が見え、下を読んでいる間は新着で行が動かない。
func TestListen_ScrollPosition(t *testing.T) {
	run(t, func(x *screenTest) {
		x.listening("9100")
		for i := range 40 {
			x.receive(fmt.Sprintf("old-%02d", i))
		}
		x.receive("newest")
		x.top("newest")

		x.Scroll(ui.Point{X: 400, Y: 500}, 0, 600)
		x.Advance(time.Second)
		x.WantNot("newest")
		before := x.top("old-25")
		x.receive("a", "b", "c")
		if after := x.top("old-25"); after != before {
			t.Errorf("読んでいる行が動いた: %v → %v", before, after)
		}
		x.Scroll(ui.Point{X: 400, Y: 500}, 0, -5000)
		x.Advance(time.Second)
		x.receive("latest")
		x.top("latest")
	})
}

func TestListen_Copy(t *testing.T) {
	run(t, func(x *screenTest) {
		x.listening("9100")
		x.receive("payload")
		x.Click("Copy")
		x.Want("Copied")
		if got := x.Clipboard(); got != "payload" {
			t.Errorf("clipboard %q", got)
		}
		x.FailClipboard(errors.New("clipboard is busy"))
		x.Click("Copy")
		x.Want("Failed to copy", "clipboard is busy")
	})
}

func TestShownText(t *testing.T) {
	long := strings.Repeat("あ", maxShown) // 1 文字 3 バイトなので、上限が文字の途中に来る。
	for _, tt := range []struct {
		name     string
		encoding domain.PayloadEncoding
		data     string
		want     string
		cut      bool
	}{
		{"text", domain.EncodingText, "a\nb", "a\nb", false},
		{"json", domain.EncodingJSON, `{"a":1}`, "{\n  \"a\": 1\n}", false},
		{"fixed", domain.EncodingFixed, "AB", "00000000  41 42                                             |AB|", false},
		{"文字でない text", domain.EncodingText, "\xff", "00000000  ff                                                |.|", false},
		{"上限ちょうど", domain.EncodingText, long[:maxShown/3*3], long[:maxShown/3*3], false},
		{"長い text", domain.EncodingText, long, long[:maxShown/3*3], true},
	} {
		got, cut := shownText(domain.Message{Encoding: tt.encoding, Data: []byte(tt.data)})
		if got != tt.want || cut != tt.cut {
			t.Errorf("%s: %d bytes %t, want %d %t", tt.name, len(got), cut, len(tt.want), tt.cut)
		}
	}
	if got, cut := shownText(domain.Message{Encoding: domain.EncodingFixed, Data: make([]byte, 65507)}); !cut || strings.Count(got, "\n") != maxShown/16-1 {
		t.Errorf("長い 16 進: %d 行, %t", strings.Count(got, "\n")+1, cut)
	}
}

// ウィンドウを最小にしても、どの操作もはみ出さずに押せる。
func TestScreen_FitsSmallestWindow(t *testing.T) {
	run(t, func(x *screenTest) {
		x.Resize(uitest.SmallestWidth, uitest.SmallestHeight)
		x.Settle()
		x.Fill("Port", "1")
		x.Click("fixed")
		x.Click("Add Field")
		x.Choose("Field 1 type", "uint8")
		x.Click("Delete field 1")
		x.Click("Send Packet")
		x.Click("Listen")
		x.Fill("Port", "9100")
		x.Click("Start Listening")
		x.receive("payload")
		x.Click("Copy")
		x.Click("Clear")
		x.Click("Stop")
	})
}
