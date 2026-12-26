package mqttapp

import (
	"errors"
	"slices"
	"strings"
	"testing"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
)

func TestScan(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		h.must(h.StartScan(id))
		h.must(h.StartScan(id)) // 2 回目は増やさない。
		if len(h.clients) != 2 || !h.last().Scanning {
			t.Fatalf("clients %d, last %+v", len(h.clients), h.last())
		}
		scanner := h.clients[1]
		if !strings.HasPrefix(scanner.config.ClientID, "wirexa-scan-") || scanner.config.Broker != f.config.Broker {
			t.Errorf("config %+v", scanner.config)
		}
		h.wantCalls(f, 1) // 元の接続では何もしない。
		h.wantSubs()
		scanner.handlers["#"]("x/y", nil, 0, false)
		if !slices.Equal(h.rec.topics, []string{"x/y"}) || len(h.rec.messages) != 0 {
			t.Errorf("topics %v, messages %v", h.rec.topics, h.rec.messages)
		}

		h.must(h.StopScan(id))
		h.must(h.StopScan(id))
		if last := h.last(); last.Scanning || last.Cause != nil {
			t.Errorf("last %+v", last)
		}
		h.wantCalls(scanner, 0, "connect", "subscribe # 0", "disconnect")
		h.must(h.StartScan(id)) // 止めた後にもう一度始められる。
		if !isNotFound(h.StartScan("unknown")) || !isNotFound(h.StopScan("unknown")) {
			t.Error("ない接続をスキャンできた")
		}
	})
}

// スキャンの接続が切れたら終える。元の接続には影響しない。
func TestScan_ConnectionLost(t *testing.T) {
	run(t, func(h *harness) {
		id, _ := h.dial()
		h.must(h.StartScan(id))
		old := h.clients[1]
		old.lose()
		if last := h.last(); last.Scanning || !errors.Is(last.Cause, errNetwork) || last.State != domain.StateConnected {
			t.Errorf("last %+v", last)
		}
		h.wantCalls(old, 0, "connect", "subscribe # 0", "disconnect")
		h.must(h.StartScan(id))
		old.onLost(errNetwork) // 前のスキャンの通知で、今のスキャンを止めない。
		if !h.last().Scanning {
			t.Error("今のスキャンが止まった")
		}
	})
}

func TestScan_StartFailure(t *testing.T) {
	run(t, func(h *harness) {
		id, _ := h.dial()
		for _, call := range []string{"connect", "subscribe # 0"} {
			h.setup = func(f *fakeClient) { f.fail[call] = errNetwork }
			before := len(h.rec.statuses)
			if err := h.StartScan(id); !errors.Is(err, errNetwork) {
				t.Errorf("%s: err %v", call, err)
			}
			if h.last(); len(h.rec.statuses) != before { // 失敗は戻り値で分かるので、重ねて知らせない。
				t.Errorf("%s: 知らせた %+v", call, h.last())
			}
		}
		h.setup = func(*fakeClient) {}
		h.must(h.StartScan(id))
	})
}

// 始まる前に止める。待っている 2 つの呼び出しがどちらも戻り、後から始まらない。
func TestScan_InterruptedWhileStarting(t *testing.T) {
	for name, interrupt := range map[string]func(h *harness, id string) error{
		"stop":       func(h *harness, id string) error { return h.StopScan(id) },
		"disconnect": func(h *harness, id string) error { return h.Disconnect(id) },
		"shutdown": func(h *harness, _ string) error {
			start(func() error { h.Shutdown(shutdownLimit); return nil })
			return nil
		},
	} {
		for _, call := range []string{"connect", "subscribe # 0"} {
			t.Run(name+" "+call, func(t *testing.T) {
				run(t, func(h *harness) {
					id, _ := h.dial()
					var release func()
					h.setup = func(f *fakeClient) { release = f.block(call) }
					first := start(func() error { return h.StartScan(id) })
					second := start(func() error { return h.StartScan(id) })
					if !pending(first) || !pending(second) {
						t.Error("始まる前に戻った")
					}
					h.must(interrupt(h, id))
					if err1, err2 := <-first, <-second; !errors.Is(err1, errScanStopped) || !errors.Is(err2, errScanStopped) {
						t.Errorf("err %v, %v", err1, err2)
					}
					h.last()
					before := len(h.rec.statuses)
					release()
					if h.last(); len(h.rec.statuses) != before {
						t.Errorf("止めた後に知らせた: %+v", h.last())
					}
				})
			})
		}
	}
}

// スキャンは切断と一緒に終わる。終了処理は、スキャンの切断も待つ。
func TestScan_EndsWithConnection(t *testing.T) {
	run(t, func(h *harness) {
		id, _ := h.dial()
		h.must(h.StartScan(id))
		release := h.clients[1].block("disconnect")
		h.must(h.Disconnect(id))
		if h.last().Scanning {
			t.Error("切断した後もスキャン中")
		}
		if h.Shutdown(shutdownLimit) {
			t.Error("スキャンの切断を待たなかった")
		}
		release()
	})
}
