package httpui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// draft は編集中のリクエスト。種類を切り替えて見えなくなった入力も持ち続ける。
type draft struct {
	method, url *ui.Signal[string]
	params      *rows[pairRow]
	headers     *rows[pairRow]

	bodyType   *ui.Signal[string]
	json, text *editor.State
	urlEncoded *rows[pairRow]
	form       *rows[formRow]
	file       *ui.Signal[string]

	authType, username, password, token *ui.Signal[string]

	timeout, maxResponse, proxyMode, proxyURL *ui.Signal[string]
	verifyTLS, disableRedirects               *ui.Signal[bool]

	doc *editor.State
}

func newDraft() *draft {
	text := func() *ui.Signal[string] { return ui.NewSignal("") }
	d := &draft{
		method: text(), url: text(), params: newRows(newPairRow), headers: newRows(newPairRow),
		bodyType: text(), json: newEditor("json"), text: newEditor(""), urlEncoded: newRows(newPairRow), form: newRows(newFormRow), file: text(),
		authType: text(), username: text(), password: text(), token: text(),
		timeout: text(), maxResponse: text(), proxyMode: text(), proxyURL: text(),
		verifyTLS: ui.NewSignal(false), disableRedirects: ui.NewSignal(false),
		doc: newEditor("markdown"),
	}
	r := domain.NewRequest()
	d.load(&r)
	return d
}

// load は r を編集できるようにする。
func (d *draft) load(r *domain.Request) {
	d.method.Set(r.Method)
	d.url.Set(r.URL)
	d.params.set(convert(r.Params, loadPair))
	d.headers.set(convert(r.Headers, loadPair))

	d.bodyType.Set(string(r.Body.Type))
	d.json.Buffer.Reset(r.Body.JSON)
	d.text.Buffer.Reset(r.Body.Text)
	d.urlEncoded.set(convert(r.Body.URLEncoded, loadPair))
	d.form.set(convert(r.Body.Form, loadFormRow))
	d.file.Set(r.Body.File)

	d.authType.Set(string(r.Auth.Type))
	d.username.Set(r.Auth.Username)
	d.password.Set(r.Auth.Password)
	d.token.Set(r.Auth.Token)

	d.timeout.Set(numberText(r.Settings.TimeoutSec))
	d.maxResponse.Set(numberText(r.Settings.MaxResponseMB))
	d.proxyMode.Set(string(r.Settings.ProxyMode))
	d.proxyURL.Set(r.Settings.ProxyURL)
	d.verifyTLS.Set(!r.Settings.InsecureSkipVerify)
	d.disableRedirects.Set(r.Settings.DisableRedirects)

	d.doc.Buffer.Reset(r.Doc)
}

// request は今の内容を返す。
func (d *draft) request() domain.Request {
	return domain.Request{
		Method: d.method.Get(), URL: d.url.Get(), Doc: textOf(d.doc),
		Params: convert(d.params.items.Get(), (*pairRow).pair), Headers: convert(d.headers.items.Get(), (*pairRow).pair),
		Body: domain.Body{
			Type: domain.BodyType(d.bodyType.Get()), JSON: textOf(d.json), Text: textOf(d.text), File: d.file.Get(),
			URLEncoded: convert(d.urlEncoded.items.Get(), (*pairRow).pair), Form: convert(d.form.items.Get(), (*formRow).toDomain),
		},
		Auth: domain.Auth{Type: domain.AuthType(d.authType.Get()), Username: d.username.Get(), Password: d.password.Get(), Token: d.token.Get()},
		Settings: domain.Settings{
			TimeoutSec: limit(d.timeout.Get()), MaxResponseMB: limit(d.maxResponse.Get()),
			ProxyMode: domain.ProxyMode(d.proxyMode.Get()), ProxyURL: d.proxyURL.Get(),
			InsecureSkipVerify: !d.verifyTLS.Get(), DisableRedirects: d.disableRedirects.Get(),
		},
	}
}

// composing は、エディターで文字を変換している途中かを返す。
func (d *draft) composing() bool {
	return d.json.Composing() || d.text.Composing() || d.doc.Composing()
}

// textOf は本文を返す。Version を読むので、束縛の中で使えば編集に付いてくる。
func textOf(st *editor.State) string {
	st.Version()
	return st.Buffer.String()
}

// limit は設定の欄を読む。空欄と、読めない入力は、既定を表す 0 にする。
func limit(text string) int {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return 0
	}
	return max(n, 0)
}

func numberText(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// rows は、足したり消したりできる入力の行。
type rows[T any] struct {
	items *ui.Signal[[]*T]
	make  func() *T
}

func newRows[T any](newRow func() *T) *rows[T] {
	return &rows[T]{items: ui.NewSignalFunc([]*T(nil), nil), make: newRow}
}

func (r *rows[T]) set(items []*T) { r.items.Set(items) }

func (r *rows[T]) add() { r.items.Set(append(slices.Clone(r.items.Peek()), r.make())) }

func (r *rows[T]) remove(item *T) {
	r.items.Set(slices.DeleteFunc(slices.Clone(r.items.Peek()), func(other *T) bool { return other == item }))
}

// position は item が何行目かを 1 から数えて返す。
func (r *rows[T]) position(item *T) int { return slices.Index(r.items.Get(), item) + 1 }

func convert[A, B any](in []A, f func(A) B) []B {
	out := make([]B, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

// pairRow は、名前と値の 1 行。
type pairRow struct {
	key, value *ui.Signal[string]
	enabled    *ui.Signal[bool]
}

func newPairRow() *pairRow { return loadPair(domain.Pair{Enabled: true}) }

func loadPair(p domain.Pair) *pairRow {
	return &pairRow{key: ui.NewSignal(p.Key), value: ui.NewSignal(p.Value), enabled: ui.NewSignal(p.Enabled)}
}

func (r *pairRow) pair() domain.Pair {
	return domain.Pair{Key: r.key.Get(), Value: r.value.Get(), Enabled: r.enabled.Get()}
}

// formRow は form-data の 1 行。
type formRow struct {
	key, value, file, kind, contentType *ui.Signal[string]
	enabled                             *ui.Signal[bool]
}

func newFormRow() *formRow { return loadFormRow(domain.FormRow{Kind: domain.FormText, Enabled: true}) }

func loadFormRow(r domain.FormRow) *formRow {
	return &formRow{
		key: ui.NewSignal(r.Key), value: ui.NewSignal(r.Value), file: ui.NewSignal(r.File),
		kind: ui.NewSignal(string(r.Kind)), contentType: ui.NewSignal(r.ContentType), enabled: ui.NewSignal(r.Enabled),
	}
}

func (r *formRow) toDomain() domain.FormRow {
	return domain.FormRow{
		Key: r.key.Get(), Value: r.value.Get(), File: r.file.Get(),
		Kind: domain.FormRowKind(r.kind.Get()), ContentType: r.contentType.Get(), Enabled: r.enabled.Get(),
	}
}
