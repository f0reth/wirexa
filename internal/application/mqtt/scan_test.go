package mqttapp

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// scan はスキャンを始め、進めるところまで進める。
func (h *harness) scan(id string) (stop context.CancelFunc, done <-chan error) {
	ctx, stop := context.WithCancel(h.t.Context())
	return stop, start(func() error { return h.Scan(ctx, id) })
}

func TestScan(t *testing.T) {
	run(t, func(h *harness) {
		id, f := h.dial()
		before := len(h.rec.statuses)
		stop, done := h.scan(id)
		if len(h.clients) != 2 || !pending(done) {
			t.Fatalf("clients %d, 終わった %t", len(h.clients), !pending(done))
		}
		scanner := h.clients[1]
		if !strings.HasPrefix(scanner.config.ClientID, "wirexa-scan-") || scanner.config.Broker != f.config.Broker {
			t.Errorf("config %+v", scanner.config)
		}
		scanner.handlers["#"]("x/y", nil, 0, false)
		if !slices.Equal(h.rec.topics, []string{"x/y"}) || len(h.rec.messages) != 0 {
			t.Errorf("topics %v, messages %v", h.rec.topics, h.rec.messages)
		}
		// 止めてすぐ始めても、前のスキャンの終わりが今のスキャンを止めない。
		stop()
		stop2, done2 := h.scan(id)
		h.must(<-done)
		h.wantCalls(scanner, 0, "connect", "subscribe # 0", "disconnect")
		if !pending(done2) {
			t.Error("今のスキャンが止まった")
		}
		stop2()
		h.must(<-done2)
		h.wantCalls(f, 1) // 元の接続では何もしない。
		if h.last(); len(h.rec.statuses) != before {
			t.Errorf("元の接続の状態が変わった: %+v", h.last())
		}
		if !isNotFound(h.Scan(h.t.Context(), "unknown")) {
			t.Error("ない接続をスキャンできた")
		}
	})
}

// 始められないときや切れたときは、理由を返して片付ける。元の接続には影響しない。
func TestScan_Failure(t *testing.T) {
	run(t, func(h *harness) {
		id, _ := h.dial()
		for _, call := range []string{"connect", "subscribe # 0"} {
			h.setup = func(f *fakeClient) { f.fail[call] = errNetwork }
			if err := h.Scan(h.t.Context(), id); !errors.Is(err, errNetwork) {
				t.Errorf("%s: err %v", call, err)
			}
		}
		h.setup = func(*fakeClient) {}
		stop, done := h.scan(id)
		defer stop()
		scanner := h.clients[len(h.clients)-1]
		scanner.lose()
		if err := <-done; !errors.Is(err, errNetwork) || !strings.Contains(err.Error(), "stopped") {
			t.Errorf("err %v", err)
		}
		h.wantCalls(scanner, 0, "connect", "subscribe # 0", "disconnect")
		h.must(h.Subscribe(id, "a", 0))
	})
}

// どの段階で止めても失敗にはならず、スキャンの接続も残らない。
func TestScan_Interrupted(t *testing.T) {
	for name, interrupt := range map[string]func(h *harness, id string, stop func()){
		"stop":       func(_ *harness, _ string, stop func()) { stop() },
		"disconnect": func(h *harness, id string, _ func()) { h.must(h.Disconnect(id)) },
		"shutdown": func(h *harness, _ string, _ func()) {
			start(func() error { h.Shutdown(shutdownLimit); return nil })
		},
	} {
		for _, call := range []string{"connect", "subscribe # 0", "running"} {
			t.Run(name+" "+call, func(t *testing.T) {
				run(t, func(h *harness) {
					id, _ := h.dial()
					var release func()
					h.setup = func(f *fakeClient) { release = f.block(call) }
					stop, done := h.scan(id)
					defer stop()
					if !pending(done) {
						t.Error("止める前に戻った")
					}
					interrupt(h, id, stop)
					release()
					h.must(<-done)
				})
			})
		}
	}
}

// 終了処理は、スキャンの切断も待つ。
func TestScan_ShutdownWaits(t *testing.T) {
	run(t, func(h *harness) {
		id, _ := h.dial()
		stop, _ := h.scan(id)
		defer stop()
		release := h.clients[1].block("disconnect")
		if h.Shutdown(shutdownLimit) {
			t.Error("スキャンの切断を待たなかった")
		}
		release()
	})
}
