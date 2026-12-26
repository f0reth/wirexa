package udpui

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/udp"
	"github.com/f0reth/Wirexa/internal/presentation/async"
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
	*ui.Tester
	t       *testing.T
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
	synctest.Test(t, func(t *testing.T) {
		udp := &fakeUDP{}
		sc := New(udp, func(events domain.Events) Listener { udp.events = events; return udp }, targets, async.Go{}, async.Go{})
		x := &screenTest{Tester: ui.NewTester(func() {
			ui.Row().Style(page).Children(func() {
				ui.Column().Style(s.Width(240), s.Height(s.Fill)).Children(sc.Sidebar)
				ui.Column().Style(s.Grow(1), s.Height(s.Fill)).Children(sc.Main)
			})
		}, 1000, 700), t: t, udp: udp, targets: targets}
		x.settle()
		test(x)
		if u := x.Untracked(); len(u) > 0 {
			t.Errorf("更新されない読み取り: %v", u)
		}
	})
}

func (x *screenTest) click(name string) {
	x.t.Helper()
	if err := x.Click(name); err != nil {
		x.t.Fatalf("%v: %q", err, x.Texts())
	}
	x.settle()
}

// settle は処理の結果を画面に出す。
func (x *screenTest) settle() {
	synctest.Wait()
	x.Frame()
}

// fill は欄の中身を text に置き換える。
func (x *screenTest) fill(name, text string) {
	x.t.Helper()
	x.click(name) // 見出しを押しても、その欄に移る。
	x.Command("selectAll")
	x.Key(0, ui.KeyBackspace)
	x.Type(text)
}

// choose は name の選択欄で option を選ぶ。
func (x *screenTest) choose(name, option string) {
	x.t.Helper()
	x.click(name)
	x.click(option)
	x.Advance(time.Second) // 閉じる動きを終わらせる
}

func (x *screenTest) want(texts ...string) {
	x.t.Helper()
	for _, text := range texts {
		if !x.HasText(text) {
			x.t.Errorf("%q が見えない: %q", text, x.Texts())
		}
	}
}

func (x *screenTest) wantNot(texts ...string) {
	x.t.Helper()
	for _, text := range texts {
		if x.HasText(text) {
			x.t.Errorf("%q が見える: %q", text, x.Texts())
		}
	}
}

// access は name の要素を返す。見出しの文字と入力欄の両方があれば、入力欄を選ぶ。
func (x *screenTest) access(name string) ui.AccessInfo {
	x.t.Helper()
	all := x.AccessAll()
	for i := range all {
		if all[i].Name == name && all[i].Focusable {
			return all[i]
		}
	}
	info, ok := x.AccessNamed(name)
	if !ok {
		x.t.Fatalf("%q がない: %q", name, x.Texts())
	}
	return info
}

func (x *screenTest) wantValue(name, value string) {
	x.t.Helper()
	if got := x.access(name).Value; got != value {
		x.t.Errorf("%s = %q, want %q", name, got, value)
	}
}

func (x *screenTest) wantSent(want ...domain.SendRequest) {
	x.t.Helper()
	if !reflect.DeepEqual(x.udp.sent, want) {
		x.t.Errorf("sent %+v\nwant %+v", x.udp.sent, want)
	}
}

func TestSend_TextAndJSONKeepSeparatePayloads(t *testing.T) {
	run(t, func(x *screenTest) {
		x.fill("Host", "192.168.0.10")
		x.fill("Port", " 5000 ")
		x.fill("Payload", "hello")
		x.click("json")
		x.wantValue("Payload", "")
		x.fill("Payload", `{"a": 1}`)
		x.click("fixed")
		if _, ok := x.AccessNamed("Payload"); ok {
			t.Error("fixed でペイロード欄が残っている")
		}
		x.click("text")
		x.wantValue("Payload", "hello")
		x.click("Send Packet")
		x.want("Sent 5 bytes to 192.168.0.10:5000")
		x.click("json")
		x.click("Send Packet")
		req := domain.SendRequest{Host: "192.168.0.10", Port: 5000, Endianness: domain.EndiannessBig}
		text, json := req, req
		text.Encoding, text.Payload = domain.EncodingText, "hello"
		json.Encoding, json.Payload = domain.EncodingJSON, `{"a": 1}`
		x.wantSent(text, json)
	})
}

func TestSend_FixedFields(t *testing.T) {
	run(t, func(x *screenTest) {
		x.fill("Host", "h")
		x.fill("Port", "1")
		x.click("fixed")
		x.want("Total: 0 bytes")
		for range 3 {
			x.click("Add Field")
		}
		x.want("Total: 3 bytes")
		x.fill("Field 1 name", "id")
		x.choose("Field 1 type", "uint16")
		x.fill("Field 1 value", "258")
		x.fill("Field 2 length", "4")
		x.fill("Field 2 value", "ab")
		x.choose("Field 3 type", "bytes")
		x.fill("Field 3 length", "2")
		x.fill("Field 3 value", "0a0b")
		x.choose("Byte order", "little-endian")
		x.want("Total: 8 bytes")
		x.click("Delete field 2")
		x.want("Total: 4 bytes")
		x.wantValue("Field 2 value", "0a0b") // 後ろの項目が繰り上がる。
		x.click("Send Packet")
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
		x.click("fixed")
		x.click("Add Field")
		check := func(value, badge string, invalid bool) {
			t.Helper()
			x.fill("Field 1 value", value)
			x.want(badge)
			if got := x.access("Field 1 value").Invalid; got != invalid {
				t.Errorf("%q: Invalid = %t", value, got)
			}
		}
		check("", "0/1", false)
		check("hello", "5/1", true)
		x.fill("Field 1 length", "8")
		check("hello", "5/8", false)
		check("あ", "non-ASCII", true)
		x.choose("Field 1 type", "uint16")
		if _, ok := x.AccessNamed("Field 1 length"); ok {
			t.Error("数値型に長さ欄がある")
		}
		check("", "2 bytes", false)
		check("65535", "2 bytes", false)
		check("65536", "out of range", true)
		check("abc", "invalid number", true)
		x.choose("Field 1 type", "bytes")
		check("0a 1", "invalid hex", true)
		check("0a 1b", "2/8", false)
	})
}

func TestSend_BusyAndFailure(t *testing.T) {
	run(t, func(x *screenTest) {
		x.udp.block = make(chan struct{})
		x.udp.err = errors.New("invalid payload: invalid JSON")
		x.fill("Host", "h")
		x.fill("Payload", "{")
		x.click("Send Packet")
		x.want("Sending...")
		if !x.access("Sending...").Disabled {
			t.Error("送信中に押せる")
		}
		x.click("Host")
		x.Key(0, ui.KeyEnter)
		x.settle()
		if len(x.udp.sent) != 1 {
			t.Errorf("送信中に %d 回送った", len(x.udp.sent))
		}
		close(x.udp.block)
		x.settle()
		x.want("Send Packet", "Failed to send packet", "invalid payload: invalid JSON")
		x.wantNot("Sent ")
		x.wantValue("Payload", "{")
		x.Key(0, ui.KeyEnter) // 直して、Enter でも送り直せる。
		x.settle()
		if len(x.udp.sent) != 2 {
			t.Errorf("送信 %d 回", len(x.udp.sent))
		}
	})
}

// listening は port で待ち受けを始めた画面にする。
func (x *screenTest) listening(port string) {
	x.t.Helper()
	x.click("Listen")
	x.fill("Port", port)
	x.click("Start Listening")
	x.want("Listening :" + port + " (text)")
}

func TestListen_StartAndStop(t *testing.T) {
	run(t, func(x *screenTest) {
		x.click("Listen")
		x.fill("Port", "9100")
		x.click("json")
		x.udp.block = make(chan struct{})
		x.click("Start Listening")
		x.want("Starting...")
		close(x.udp.block)
		x.settle()
		x.want("Listening :9100 (json)")
		if !x.access("Start Listening").Disabled {
			t.Error("待ち受け中に始められる")
		}
		// 別のタブを見ている間も続く。
		x.click("Send")
		x.click("Listen")
		x.want("Listening :9100 (json)")
		x.click("Stop")
		x.wantNot("Listening :9100")
		if x.access("Start Listening").Disabled {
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
		x.click("Listen")
		x.click("Start Listening")
		x.want("Failed to start listening", "invalid port: must be 1-65535")
		x.Advance(20 * time.Second)
		x.wantNot("Failed to start listening")
		x.want("invalid port: must be 1-65535")
		x.udp.err = nil
		x.click("Start Listening")
		x.wantNot("invalid port")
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
		x.settle()
		x.want("Stopped listening on port 9100", "network down")
		x.wantNot("Listening :9100")

		// 止まったのと同時に Stop を押しても、2 重に失敗を知らせない。
		x.udp.err = nil
		x.click("Start Listening")
		x.want("Listening :9100")
		x.udp.err = &cmn.NotFoundError{Resource: "listener", ID: "9100"}
		x.click("Stop")
		x.wantNot("Listening :9100", "Failed to stop listening")
	})
}

func (x *screenTest) receive(payloads ...string) {
	for _, p := range payloads {
		x.udp.events.Received(domain.Message{Time: time.Now(), RemoteAddr: "127.0.0.1:50000", Encoding: domain.EncodingText, Data: []byte(p)})
	}
	time.Sleep(async.Interval)
	x.settle()
}

func TestListen_HistoryIsCapped(t *testing.T) {
	run(t, func(x *screenTest) {
		x.listening("9100")
		x.want("Received (0)")
		x.receive("a", "b")
		x.want("Received (2)")
		x.receive(strings.Split(strings.Repeat("x,", maxQueued+9), ",")...)
		x.want(fmt.Sprintf("Received (%d), 10 dropped", maxHistory))
	})
}

func (x *screenTest) top(text string) float32 {
	x.t.Helper()
	box, ok := x.Find(text)
	if !ok {
		x.t.Fatalf("%q が見えない: %q", text, x.Texts())
	}
	return box.Y
}

func TestListen_NewestFirstAndClear(t *testing.T) {
	run(t, func(x *screenTest) {
		x.listening("9100")
		x.want("No messages received yet")
		x.receive("first", "second")
		x.receive("third")
		x.wantNot("No messages received yet")
		x.want("127.0.0.1:50000", "5 bytes")
		if a, b, c := x.top("third"), x.top("second"), x.top("first"); a >= b || b >= c {
			t.Errorf("新しい順でない: %v %v %v", a, b, c)
		}
		x.click("Clear")
		x.want("Received (0)", "No messages received yet", "Listening :9100 (text)")
		x.receive("after")
		x.want("Received (1)", "after")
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
		x.wantNot("newest")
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
		x.click("Copy")
		x.want("Copied")
		if got := x.Clipboard(); got != "payload" {
			t.Errorf("clipboard %q", got)
		}
		x.FailClipboard(errors.New("clipboard is busy"))
		x.click("Copy")
		x.want("Failed to copy", "clipboard is busy")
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
