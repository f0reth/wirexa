package httpui

import (
	"fmt"
	"path/filepath"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

var (
	formStyle  = s.Of(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(8))
	inputStyle = s.Of(s.Grow(1), s.MinWidth(80))
	formBox    = s.Of(s.Width(s.Fill), s.Gap(8), s.Padding(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6))
	fieldLabel = s.Of(s.Width(140), s.TextColor(s.Palette.TextMuted))
)

// 選択肢の表示名。
var (
	bodyTypes = []string{
		string(domain.BodyNone), string(domain.BodyJSON), string(domain.BodyText),
		string(domain.BodyForm), string(domain.BodyURLEncoded), string(domain.BodyFile),
	}
	authTypes  = []string{string(domain.AuthNone), string(domain.AuthBasic), string(domain.AuthBearer)}
	proxyModes = []string{string(domain.ProxyNone), string(domain.ProxySystem), string(domain.ProxyCustom)}
	formKinds  = []string{string(domain.FormText), string(domain.FormJSON), string(domain.FormFile)}

	bodyNames = map[string]string{
		"none": "None", "json": "JSON", "text": "Text", "form-data": "Form data", "form-urlencoded": "Form URL encoded", "file": "File",
	}
	authNames  = map[string]string{"none": "None", "basic": "Basic auth", "bearer": "Bearer token"}
	proxyNames = map[string]string{"none": "None", "system": "System", "custom": "Custom"}
	kindNames  = map[string]string{"text": "Text", "json": "JSON", "file": "File"}
)

// choice は、names の名前で options から選ばせる。
func choice(value *ui.Signal[string], options []string, names map[string]string) ui.Element {
	return ui.SelectNamed(value, options, func(v string) string { return names[v] })
}

// methodColor はメソッドを色で見分けられるようにする。明暗どちらの背景でも見える明るさにする。
func methodColor(method string) s.Color {
	hues := map[string]float32{"GET": 145, "POST": 60, "PUT": 255, "PATCH": 310, "DELETE": 25, "HEAD": 200, "OPTIONS": 200}
	return s.Oklch(0.62, 0.17, hues[method])
}

// requestTabs はリクエストの中身を編集する欄を作る。
func (sc *Screen) requestTabs() {
	d := sc.draft
	ui.Column().Style(panel, s.PaddingRight(12)).Children(func() {
		ui.Tabs(sc.tab, "Params", "Headers", "Body", "Auth", "Settings", "Doc").Label("Request").Style(s.Wrap(true))
		ui.TabPanels(sc.tab,
			func() { pairsView(d.params, "Parameter") },
			func() { pairsView(d.headers, "Header") },
			sc.bodyView, sc.authView, sc.settingsView,
			func() { editorView(d.doc, "Notes", "Notes in Markdown", sc.send) },
		).Style(formStyle)
	})
}

// rowsView は行を並べ、最後に Add を置く。
func rowsView[T any](r *rows[T], noun string, view func(item *T, label func(part string) func() string)) {
	ui.ScrollView().Style(formStyle).Children(func() {
		ui.For(r.items, func(item *T) *T { return item }, func(item *T) {
			// 同じ名前の欄が並ぶので、何番目かを付けて区別できるようにする。
			label := func(part string) func() string {
				return func() string { return fmt.Sprintf("%s %d %s", noun, r.position(item), part) }
			}
			view(item, label)
		})
		ui.Button("Add").Label("Add " + noun).OnClick(r.add)
	})
}

func pairsView(r *rows[pairRow], noun string) {
	rowsView(r, noun, func(item *pairRow, label func(string) func() string) {
		ui.Row().Style(line).Children(func() {
			ui.Checkbox(item.enabled, "").Label(label("enabled"))
			ui.TextInput(item.key).Placeholder(noun).Label(label("name")).Style(inputStyle)
			ui.TextInput(item.value).Placeholder("Value").Label(label("value")).Style(inputStyle)
			removeButton(r, item, label)
		})
	})
}

func removeButton[T any](r *rows[T], item *T, label func(string) func() string) {
	widgets.IconButton(widgets.IconTrash, "Remove", func() { r.remove(item) }).Label(label("remove"))
}

func (sc *Screen) bodyView() {
	d := sc.draft
	choice(d.bodyType, bodyTypes, bodyNames).Label("Body type")
	views := map[domain.BodyType]func(){
		domain.BodyNone: func() { ui.Text("This request has no body").Style(muted) },
		domain.BodyJSON: func() {
			editorView(d.json, "JSON body", `{"key": "value"}`, sc.send)
			lintJSON(d.json, sc.runner)
		},
		domain.BodyText:       func() { editorView(d.text, "Text body", "Enter body content...", sc.send) },
		domain.BodyURLEncoded: func() { pairsView(d.urlEncoded, "Field") },
		domain.BodyForm:       sc.formView,
		domain.BodyFile: func() {
			ui.Row().Style(line).Children(func() {
				sc.fileField(d.file, func(part string) func() string { return func() string { return "Body " + part } })
			})
		},
	}
	ui.DynamicOn(d.bodyType.Get, func(kind string) { views[domain.BodyType(kind)]() })
}

func (sc *Screen) formView() {
	r := sc.draft.form
	rowsView(r, "Field", func(item *formRow, label func(string) func() string) {
		ui.Column().Style(formBox).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Checkbox(item.enabled, "").Label(label("enabled"))
				ui.TextInput(item.key).Placeholder("Field").Label(label("name")).Style(s.Grow(1), s.MinWidth(0))
				choice(item.kind, formKinds, kindNames).Label(label("type")).Style(s.MinWidth(0), s.Width(84))
				removeButton(r, item, label)
			})
			ui.Row().Style(line).Children(func() {
				ui.DynamicOn(item.kind.Get, func(kind string) { sc.formValue(item, domain.FormRowKind(kind), label) })
				ui.TextInput(item.contentType).Placeholder(func() string { return autoContentType(item) }).
					Label(label("Content-Type")).Style(s.Width(140))
			})
		})
	})
}

func (sc *Screen) formValue(item *formRow, kind domain.FormRowKind, label func(string) func() string) {
	switch kind {
	case domain.FormFile:
		sc.fileField(item.file, label)
	case domain.FormJSON:
		ui.TextArea(item.value).Placeholder(`{"key": "value"}`).Label(label("value")).
			Invalid(func() bool { return diagnose(item.value.Get()) != nil }).
			Style(s.Width(s.Fill), s.Font("monospace"), s.MinHeight(60))
	case domain.FormText:
		ui.TextInput(item.value).Placeholder("Value").Label(label("value")).Style(inputStyle)
	}
}

// autoContentType は、Content-Type を入力しないときに送るものを返す。
func autoContentType(item *formRow) string {
	switch domain.FormRowKind(item.kind.Get()) {
	case domain.FormJSON:
		return "application/json"
	case domain.FormFile:
		if path := item.file.Get(); path != "" {
			return domain.FileContentType(path)
		}
	case domain.FormText:
	}
	return "Content-Type"
}

// fileField は送るファイルを選ぶ欄を作る。画面にはファイル名だけを出し、パスは説明で見せる。
func (sc *Screen) fileField(path *ui.Signal[string], label func(part string) func() string) {
	ui.Row().Style(s.Grow(1), s.MinWidth(140), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Button("Browse...").Label(label("browse")).OnClick(func() {
			chosen, err := sc.files.Open()
			if err != nil {
				widgets.NotifyError(sc.c, "Failed to open the file dialog", err)
			} else if chosen != "" {
				path.Set(chosen)
			}
		})
		ui.Show(func() bool { return path.Get() != "" }, func() {
			ui.Text(func() string { return filepath.Base(path.Get()) }).Tooltip(path).Style(widgets.OneLine)
			widgets.IconButton(widgets.IconX, "Clear the file", func() { path.Set("") }).Label(label("clear"))
		}, func() { ui.Text("No file selected").Style(widgets.OneLine, muted) })
	})
}

func (sc *Screen) authView() {
	d := sc.draft
	choice(d.authType, authTypes, authNames).Label("Auth type")
	ui.DynamicOn(d.authType.Get, func(kind string) {
		switch domain.AuthType(kind) {
		case domain.AuthBasic:
			field("Username", func() ui.Element { return ui.TextInput(d.username).Style(inputStyle) })
			field("Password", func() ui.Element { return ui.TextInput(d.password).Password(true).Style(inputStyle) })
		case domain.AuthBearer:
			field("Token", func() ui.Element { return ui.TextInput(d.token).Style(inputStyle) })
		case domain.AuthNone:
		}
	})
}

func (sc *Screen) settingsView() {
	d := sc.draft
	number := func(value *ui.Signal[string], byDefault int) func() ui.Element {
		return func() ui.Element {
			return ui.TextInput(value).Placeholder(strconv.Itoa(byDefault)).
				Invalid(func() bool { return value.Get() != "" && limit(value.Get()) == 0 }).Style(s.Width(100))
		}
	}
	ui.ScrollView().Style(formStyle).Children(func() {
		field("Timeout (s)", number(d.timeout, domain.DefaultTimeoutSec))
		field("Max response (MB)", number(d.maxResponse, domain.DefaultMaxResponseMB))
		ui.Row().Style(line).Children(func() {
			ui.Text("Proxy").Style(fieldLabel)
			choice(d.proxyMode, proxyModes, proxyNames).Label("Proxy mode").Style(s.Width(120))
		})
		ui.Show(func() bool { return d.proxyMode.Get() == string(domain.ProxyCustom) }, func() {
			field("Proxy URL", func() ui.Element { return ui.TextInput(d.proxyURL).Placeholder("http://proxy:8080").Style(inputStyle) })
		})
		ui.Checkbox(d.verifyTLS, "Verify TLS certificate")
		ui.Checkbox(d.disableRedirects, "Disable redirects")
	})
}

// field は、幅をそろえた見出しと、その右に置く入力欄を作る。
func field(text string, control func() ui.Element) {
	ui.Row().Style(line).Children(func() {
		label := ui.Text(text).Style(fieldLabel)
		control().LabelledBy(label)
	})
}
