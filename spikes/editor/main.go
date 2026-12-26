// Package main は日本語入力とコードエディターが実用になるかを確かめるスパイク (S2)。
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// validateDelay は入力が止まってから検証を始めるまでの時間。
const validateDelay = 200 * time.Millisecond

const sample = `{
  "name": "日本語の値",
  "tags": ["a", "b"],
  "count": 1
}
`

const checklist = "確認: ①URL欄と左のエディターで日本語を変換・確定 ②変換中のEnter・Esc・矢印 ③候補の表示位置 " +
	"④JSONを壊すと波線が出る ⑤「編集欄に5MB」で入力とスクロール ⑥右の「5MB」「5MB 1行」でスクロール・選択・Ctrl+F"

var (
	page  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8), s.Padding(12))
	row   = s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))
	fill  = s.Of(s.Width(s.Fill), s.Grow(1))
	muted = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
)

// app は画面の状態。
type app struct {
	url      *ui.Signal[string]
	problem  *ui.Signal[string]
	split    *ui.Signal[float32]
	body     *editor.State
	response *editor.State
	// cancelValidation は予約中の検証を取り消す。main スレッドだけで触る。
	cancelValidation func()
}

func newState(text string, readOnly bool) *editor.State {
	buf := editor.NewBuffer(text)
	buf.SetLanguage(editor.LanguageFor("body.json"))
	return &editor.State{Buffer: buf, ReadOnly: readOnly}
}

func newApp() *app {
	return &app{
		url:      ui.NewSignal("https://example.com/"),
		problem:  ui.NewSignal(""),
		split:    ui.NewSignal(float32(50)),
		body:     newState(sample, false),
		response: newState("", true),

		cancelValidation: func() {},
	}
}

// diagnose は JSON の最初の構文エラーを返す。正しければ nil。
func diagnose(text string) []editor.Diagnostic {
	var raw json.RawMessage
	err := json.Unmarshal([]byte(text), &raw)
	if err == nil {
		return nil
	}
	end := len(text)
	if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
		end = min(int(syntax.Offset), len(text))
	}
	return []editor.Diagnostic{{Start: max(end-1, 0), End: end, Severity: editor.SeverityError, Message: err.Error()}}
}

// show は検証の結果を波線と状態欄に出す。
func (a *app) show(snap editor.Snapshot, ds []editor.Diagnostic) {
	a.body.SetDiagnostics(snap.Version(), ds)
	if len(ds) == 0 {
		a.problem.Set("JSON OK")
		return
	}
	pos := snap.Pos(ds[0].Start)
	a.problem.Set(fmt.Sprintf("%d:%d %s", pos.Line+1, pos.Col+1, ds[0].Message))
}

// scheduleValidation は入力が止まるのを待ち、別の goroutine で検証する。
func (a *app) scheduleValidation(c *ui.Context) {
	a.cancelValidation = c.After(validateDelay, func() {
		snap := a.body.Buffer.Snapshot()
		go func() {
			ds := diagnose(snap.String())
			c.Post(func() { a.show(snap, ds) })
		}()
	})
}

func (a *app) view() {
	c := ui.Current()
	// エディターは変換中の文字も本文に入れるので、確定か取り消しまで検証を始めない。
	// 確定で本文が変わらないこともあるため、本文の版と変換中かの両方を見る。
	type progress struct {
		version   uint64
		composing bool
	}
	ui.Watch(func() progress {
		return progress{version: a.body.Version(), composing: a.body.Composing()}
	}, func(now, _ progress) {
		a.cancelValidation()
		if !now.composing {
			a.scheduleValidation(c)
		}
	})

	ui.Column().Style(page).Children(func() {
		ui.Text(checklist).Style(muted)
		ui.TextInput(a.url).Label("URL").Style(s.Width(s.Fill))
		ui.Row().Style(row).Children(func() {
			ui.Button("編集欄に5MB").OnClick(func() { a.body.Buffer.Set(largeJSON(5<<20, true)) })
			ui.Button("編集欄を戻す").OnClick(func() { a.body.Buffer.Set(sample) })
			ui.Button("5MB").OnClick(func() { a.response.Buffer.Reset(largeJSON(5<<20, true)) })
			ui.Button("5MB 1行").OnClick(func() { a.response.Buffer.Reset(largeJSON(5<<20, false)) })
			ui.Button("折り返し").OnClick(func() {
				a.response.SoftWrap = !a.response.SoftWrap
				a.response.Refresh()
			})
		})
		ui.SplitPercent(a.split, func() {
			editor.View(a.body).Style(s.Width(s.Fill), s.Height(s.Fill)).Label("Body")
		}, func() {
			editor.View(a.response).Style(s.Width(s.Fill), s.Height(s.Fill)).Label("Response")
		}).Style(fill)
		ui.Text(func() string {
			pos := a.body.CursorPos()
			return fmt.Sprintf("%d:%d  変換中: %t  %s", pos.Line+1, pos.Col+1, a.body.Composing(), a.problem.Get())
		}).Style(muted)
	})
}

// largeJSON は約 size バイトの JSON の配列を作る。pretty なら 1 要素 1 行にする。
func largeJSON(size int, pretty bool) string {
	sep := ","
	if pretty {
		sep = ",\n  "
	}
	var b strings.Builder
	b.Grow(size + 256)
	b.WriteString("[")
	for i := 0; b.Len() < size; i++ {
		if i > 0 {
			b.WriteString(sep)
		}
		fmt.Fprintf(&b, `{"id": %d, "name": "項目 %d", "active": true, "score": %d.5, "note": null}`, i, i, i%100)
	}
	b.WriteString("]")
	return b.String()
}

func main() {
	a := newApp()
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:   "Wirexa Spike Editor",
			Width:   1200,
			Height:  760,
			Content: ui.View(a.view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
