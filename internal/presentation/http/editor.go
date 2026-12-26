package httpui

import (
	"encoding/json"
	"errors"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/f0reth/Wirexa/internal/presentation/async"
)

// lintDelay は、入力が止まってから JSON を調べるまでの時間。
const lintDelay = 200 * time.Millisecond

// newEditor は複数行の入力を作る。language は色分けの名前で、空なら色分けしない。
func newEditor(language string) *editor.State {
	buf := editor.NewBuffer("")
	buf.SetLanguage(editor.LanguageNamed(language))
	return &editor.State{Buffer: buf, SoftWrap: true, NoStickyScroll: true, NoScrollPastEnd: true}
}

// editorView は st を編集する欄を作る。Ctrl+Enter で submit を呼ぶ。
func editorView(st *editor.State, label, placeholder string, submit func()) {
	st.Label, st.Placeholder = label, placeholder
	st.OnInput = func(ev editor.InputEvent) bool {
		if ev.Kind != editor.InputKeyDown || ev.Key != ui.KeyEnter || ev.Mods != ui.Cmd {
			return false
		}
		submit()
		return true
	}
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6), s.Overflow(s.Clip)).
		Children(func() { editor.View(st).Style(s.Width(s.Fill), s.Height(s.Fill)) })
}

// lintJSON は st の JSON の誤りに波線を引く。
func lintJSON(st *editor.State, runner async.Runner) {
	c := ui.Current()
	// エディターは変換中の文字も本文に入れるので、確定するまで調べない。確定で本文が変わらないこともあるので両方を見る。
	type progress struct {
		version   uint64
		composing bool
	}
	cancel := func() {}
	ui.Watch(func() progress { return progress{st.Version(), st.Composing()} }, func(now, _ progress) {
		cancel()
		if now.composing {
			return
		}
		cancel = c.After(lintDelay, func() {
			snap := st.Buffer.Snapshot()
			async.Run(c, runner, func() ([]editor.Diagnostic, error) { return diagnose(snap.String()), nil },
				func(found []editor.Diagnostic, _ error) {
					if snap.Version() == st.Version() { // 編集されていれば、次の結果を待つ。
						st.SetDiagnostics(snap.Version(), found)
					}
				})
		})
	})
}

// diagnose は JSON の最初の誤りを返す。空なら、まだ書いていないものとして誤りにしない。
func diagnose(text string) []editor.Diagnostic {
	if text == "" {
		return nil
	}
	var raw json.RawMessage
	err := json.Unmarshal([]byte(text), &raw)
	if err == nil {
		return nil
	}
	end := len(text)
	if e, ok := errors.AsType[*json.SyntaxError](err); ok {
		end = min(int(e.Offset), end)
	}
	return []editor.Diagnostic{{Start: max(end-1, 0), End: end, Severity: editor.SeverityError, Message: err.Error()}}
}
