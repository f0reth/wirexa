package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestDiagnose(t *testing.T) {
	if ds := diagnose(sample); ds != nil {
		t.Errorf("valid JSON: %v", ds)
	}
	text := "{\n  \"a\": x\n}"
	ds := diagnose(text)
	if len(ds) != 1 || text[ds[0].Start:ds[0].End] != "x" {
		t.Errorf("diagnostics %v", ds)
	}
}

// 変換を取り消すと元に戻り、確定すると 1 回だけ入ることを、URL 欄とエディターの両方で確かめる。
// 変換中の値は両者で違う (エディターは本文に入れる) ので、記録だけする。
func TestCompose(t *testing.T) {
	a := newApp()
	a.url.Set("")
	a.body.Buffer.Reset("")
	tt := ui.NewTester(a.view, 1200, 760)

	for _, tc := range []struct {
		label string
		text  func() string
	}{
		{"URL", a.url.Peek},
		{"Body", a.body.Buffer.String},
	} {
		if err := tt.Focus(tc.label); err != nil {
			t.Fatal(err)
		}
		tt.Compose("にほんご", 4)
		tt.Frame()
		tt.Compose("", 0)
		tt.Frame()
		if got := tc.text(); got != "" {
			t.Errorf("%s: 取り消した後の値 %q", tc.label, got)
		}
		tt.Compose("にほんご", 4)
		tt.Frame()
		during := tc.text()
		tt.Type("日本語")
		tt.Frame()
		if got := tc.text(); got != "日本語" {
			t.Errorf("%s: %q (変換中 %q)", tc.label, got, during)
		}
		t.Logf("%s: 変換中の値 %q", tc.label, during)
	}
}

// 変換中は検証せず、確定した後に検証する。
func TestValidationWaitsForCommit(t *testing.T) {
	a := newApp()
	a.body.Buffer.Reset("")
	tt := ui.NewTester(a.view, 1200, 760)
	if err := tt.Focus("Body"); err != nil {
		t.Fatal(err)
	}
	tt.Compose("にほんご", 4)
	for range 20 {
		tt.Advance(validateDelay)
		time.Sleep(5 * time.Millisecond)
	}
	if got := a.problem.Peek(); got != "" {
		t.Errorf("変換中に検証した: %q", got)
	}
	tt.Type("日本語")
	deadline := time.Now().Add(5 * time.Second)
	for a.problem.Peek() == "" && time.Now().Before(deadline) {
		tt.Advance(validateDelay)
		time.Sleep(5 * time.Millisecond)
	}
	if a.problem.Peek() == "" {
		t.Error("確定の後に検証しなかった")
	}
}

func TestValidationShowsProblem(t *testing.T) {
	a := newApp()
	a.body.Buffer.Reset("")
	tt := ui.NewTester(a.view, 1200, 760)
	if err := tt.Focus("Body"); err != nil {
		t.Fatal(err)
	}
	tt.Type("nul ")
	deadline := time.Now().Add(5 * time.Second)
	for len(a.body.Diagnostics()) == 0 && time.Now().Before(deadline) {
		tt.Advance(validateDelay)
		time.Sleep(5 * time.Millisecond)
	}
	if len(a.body.Diagnostics()) != 1 || !strings.HasPrefix(a.problem.Peek(), "1:") {
		t.Errorf("diagnostics %v, problem %q", a.body.Diagnostics(), a.problem.Peek())
	}
}

// 大きな本文での 1 打鍵・1 スクロールの時間を記録する。描画は CPU で行うので、実機の GPU より重い側の目安になる。
func TestLargeTextLatency(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
	}{
		{"small", sample},
		{"5MB", largeJSON(5<<20, true)},
		{"5MB single line", largeJSON(5<<20, false)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp()
			start := time.Now()
			a.body.Buffer.Reset(tc.text)
			tt := ui.NewTester(a.view, 1200, 760)
			t.Logf("open %v", time.Since(start))
			if err := tt.Focus("Body"); err != nil {
				t.Fatal(err)
			}
			measure(t, "type", func() { tt.Type("x"); tt.Frame() })
			measure(t, "scroll", func() { tt.Scroll(ui.Point{X: 300, Y: 400}, 0, 300); tt.Frame() })
			measure(t, "paint", func() { tt.Type("y"); _ = tt.Image() })
			start = time.Now()
			diagnose(tc.text)
			t.Logf("validate %v (別の goroutine)", time.Since(start))
		})
	}
}

func measure(t *testing.T, name string, fn func()) {
	t.Helper()
	const n = 30
	times := make([]time.Duration, n)
	began := time.Now()
	for i := range times {
		start := time.Now()
		fn()
		times[i] = time.Since(start)
		if time.Since(began) > 8*time.Second {
			times = times[:i+1]
			break
		}
	}
	slices.Sort(times)
	t.Logf("%s: 中央値 %v 最大 %v (%d 回)", name, times[len(times)/2], times[len(times)-1], len(times))
}
