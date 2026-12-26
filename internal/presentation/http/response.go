package httpui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"maps"
	"mime"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	// 画像の大きさを、展開する前に調べるため。
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

const (
	// maxHex は、16 進で見せるバイト数の上限。
	maxHex = 64 << 10
	// maxPixels は、表示する画像の画素数の上限。小さなファイルでも、展開すると巨大になることがある。
	maxPixels = 64 << 20
)

// body はレスポンスの本文を表示する形にしたもの。image と view のどちらもなければ、本文は空。
type body struct {
	image ui.ImageSource
	view  *editor.State
	text  string // コピーする文字列。コピーできないなら空
	note  string // 本文の上に出す注意
}

// newBody は res の本文を表示する形にする。大きいと時間がかかるので、main スレッドの外で呼ぶ。
func newBody(res *domain.Response) *body {
	b := &body{note: truncation(res)}
	if len(res.Body) == 0 {
		return b
	}
	kind, _, _ := mime.ParseMediaType(res.ContentType()) //nolint:errcheck // 読めなければ、種類が分からないものとして扱う。
	if strings.HasPrefix(kind, "image/") {
		if b.image = decodeImage(res.Body); b.image != nil {
			return b
		}
	}
	data := res.Body
	if res.Stored != nil {
		data = trimPartialRune(data)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		dump, cut := widgets.HexDump(res.Body, maxHex)
		if cut && b.note == "" {
			b.note = fmt.Sprintf("Only the first %s is shown.", sizeText(maxHex))
		}
		b.view = newViewer(dump, "")
		b.view.SoftWrap, b.view.LineNumbers = false, editor.LineNumbersOff // 桁をそろえて見せる。
		return b
	}
	text, language := string(data), languageOf(kind)
	if language == "json" {
		text = indentJSON(data)
	}
	b.view = newViewer(text, language)
	if res.Stored == nil {
		b.text = text
	}
	return b
}

// truncation は、本文が途中までしかないことの説明を返す。
func truncation(res *domain.Response) string {
	switch {
	case res.Capped:
		return fmt.Sprintf("The response was too large and only the first %s was received. The saved file will be incomplete too.", sizeText(res.Size))
	case res.Stored != nil:
		return fmt.Sprintf("Only the first %s of %s is shown. Save the body to get all of it.", sizeText(int64(len(res.Body))), sizeText(res.Size))
	default:
		return ""
	}
}

// decodeImage は、表示できない画像と大きすぎる画像には nil を返す。
func decodeImage(data []byte) ui.ImageSource {
	if c, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && int64(c.Width)*int64(c.Height) > maxPixels {
		return nil
	}
	img, err := ui.DecodeImage(data)
	if err != nil {
		return nil
	}
	return img
}

// trimPartialRune は、途中で切れた最後の文字を除く。
func trimPartialRune(data []byte) []byte {
	for i := 1; i < utf8.UTFMax && i <= len(data); i++ {
		if last := data[len(data)-i:]; utf8.RuneStart(last[0]) {
			if !utf8.FullRune(last) {
				return data[:len(data)-i]
			}
			break
		}
	}
	return data
}

// indentJSON は JSON を整形する。正しい JSON でなければ、そのまま返す。
func indentJSON(data []byte) string {
	var out bytes.Buffer
	if err := json.Indent(&out, data, "", "  "); err != nil {
		return string(data)
	}
	return out.String()
}

// languageOf は、色分けに使う言語の名前を返す。
func languageOf(kind string) string {
	for _, language := range []string{"json", "html", "xml", "css", "javascript"} {
		if strings.Contains(kind, language) {
			return language
		}
	}
	return ""
}

func newViewer(text, language string) *editor.State {
	st := newEditor(language)
	st.Buffer.Reset(text)
	st.ReadOnly, st.NoActiveLine = true, true
	st.Label = "Response body text"
	return st
}

// extensions は、保存するときの拡張子。
var extensions = map[string]string{
	"application/json": ".json", "application/pdf": ".pdf", "application/xml": ".xml", "application/zip": ".zip",
	"image/gif": ".gif", "image/jpeg": ".jpg", "image/png": ".png", "image/svg+xml": ".svg", "image/webp": ".webp",
	"text/css": ".css", "text/csv": ".csv", "text/html": ".html", "text/javascript": ".js", "text/plain": ".txt", "text/xml": ".xml",
}

// fileName は、保存するときに最初に入れておく名前を返す。
func fileName(contentType string) string {
	kind, _, _ := mime.ParseMediaType(contentType) //nolint:errcheck // 読めなければ拡張子を付けない。
	ext := extensions[kind]
	if ext == "" && strings.HasSuffix(kind, "+json") {
		ext = ".json"
	}
	return "response" + ext
}

// responseView は最後の送信の結果を出す。
func (sc *Screen) responseView() {
	type state struct {
		result  *result
		sending bool
	}
	ui.Column().Style(panel, s.PaddingLeft(12)).Children(func() {
		ui.DynamicOn(func() state { return state{sc.result.Get(), sc.sending.Get() != nil} }, func(now state) {
			switch {
			case now.sending:
				ui.Text("Sending...").Style(muted)
			case now.result == nil:
				ui.Text("Send a request to see the response").Style(muted)
			case now.result.err != nil:
				ui.Text(now.result.err.Error()).Selectable().Style(s.TextColor(s.Palette.Danger), s.Width(s.Fill))
			default:
				sc.resultView(now.result)
			}
		})
	})
}

func (sc *Screen) resultView(r *result) {
	ui.Row().Style(line).Children(func() {
		ui.Text(r.res.Status).Style(s.FontWeight(s.Bold), s.TextColor(statusColor(r.res.StatusCode)))
		ui.Text(sizeText(r.res.Size)).Style(muted)
		ui.Text(fmt.Sprintf("%d ms", r.res.Elapsed.Round(time.Millisecond).Milliseconds())).Style(muted)
	})
	ui.Tabs(sc.responseTab, "Response", "Response headers").Label("Response").Style(s.Wrap(true))
	ui.TabPanels(sc.responseTab, func() { sc.resultBody(r) }, func() { headersView(r.res.Header) }).Style(formStyle)
}

func (sc *Screen) resultBody(r *result) {
	b := r.body
	if b.image == nil && b.view == nil {
		ui.Text("No response body").Style(muted)
		return
	}
	ui.Row().Style(line).Children(func() {
		if b.text != "" {
			ui.Button("Copy body").OnClick(func() { widgets.Copy(sc.c, b.text) })
		}
		ui.Button("Save body...").OnClick(func() { sc.saveBody(&r.res) })
	})
	if b.note != "" {
		ui.Text(b.note).Style(s.Width(s.Fill), s.TextColor(s.Palette.Warning))
	}
	if b.image != nil {
		ui.Image(func() ui.ImageSource { return b.image }).Fit(ui.ScaleDown).Label("Response image").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
		return
	}
	editor.View(b.view).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
}

func headersView(header map[string][]string) {
	ui.ScrollView().Style(formStyle).Children(func() {
		for _, name := range slices.Sorted(maps.Keys(header)) {
			for _, value := range header[name] {
				ui.Column().Style(s.Width(s.Fill)).Children(func() {
					ui.Text(name).Selectable().Style(muted, s.FontSize(12))
					ui.Text(value).Selectable().Style(s.Width(s.Fill))
				})
			}
		}
	})
}

// saveBody は、選んだ場所に本文の全文を保存する。
func (sc *Screen) saveBody(res *domain.Response) {
	const failed = "Failed to save the response"
	path, err := sc.files.Save(fileName(res.ContentType()))
	if err != nil {
		widgets.NotifyError(sc.c, failed, err)
		return
	}
	if path == "" {
		return
	}
	async.Run(sc.c, sc.runner, func() (struct{}, error) { return struct{}{}, sc.requests.SaveBody(res, path) }, func(_ struct{}, err error) {
		if err != nil {
			widgets.NotifyError(sc.c, failed, err)
			return
		}
		sc.c.Toast("Saved " + filepath.Base(path))
	})
}

func statusColor(code int) s.Color {
	switch {
	case code >= 400:
		return s.Palette.Danger
	case code >= 200 && code < 300:
		return s.Palette.Success
	default:
		return s.Palette.Text
	}
}

func sizeText(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
}
