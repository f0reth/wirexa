package httpui

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/f0reth/Wirexa/internal/application/serial"
	domain "github.com/f0reth/Wirexa/internal/domain/http"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/uitest"
)

// reply は fakeSender が返すもの。
type reply struct {
	err error
	res domain.Response
}

// fakeSender は送ったものを記録し、replies に入れたものを順に返す。ctx の取り消しは見ない。
type fakeSender struct {
	replies chan reply
	sent    []domain.Request
	ctxs    []context.Context
	saved   []string
	saveErr error
}

func (f *fakeSender) Send(ctx context.Context, req domain.Request) (domain.Response, error) {
	f.sent, f.ctxs = append(f.sent, req), append(f.ctxs, ctx)
	r := <-f.replies
	return r.res, r.err
}

func (f *fakeSender) SaveBody(res *domain.Response, path string) error {
	f.saved = append(f.saved, path+": "+string(res.Body))
	return f.saveErr
}

type fakeFiles struct {
	err  error
	path string
	name string // 保存するときに示された名前
}

func (f *fakeFiles) Save(name string) (string, error) {
	f.name = name
	return f.path, f.err
}

func (f *fakeFiles) Open() (string, error) { return f.path, f.err }

type screenTest struct {
	*uitest.Tester
	sc     *Screen
	sender *fakeSender
	files  *fakeFiles
	nodes  *fakeNodes
	last   *fakeLast
}

func runScreen(t *testing.T, test func(x *screenTest)) {
	t.Helper()
	runWith(t, &fakeNodes{}, &fakeLast{}, test)
}

// runWith は、nodes と last が保存してある状態で始める。
func runWith(t *testing.T, nodes *fakeNodes, last *fakeLast, test func(x *screenTest)) {
	t.Helper()
	uitest.Run(t, func(t *testing.T) (sidebar, main func(), body func(x *uitest.Tester)) {
		t.Helper()
		sender := &fakeSender{replies: make(chan reply)}
		files := &fakeFiles{}
		sc := New(sender, files, Stores{nodes, last}, async.Go{}, &serial.Queue{})
		return sc.Sidebar, sc.Main, func(x *uitest.Tester) {
			test(&screenTest{x, sc, sender, files, nodes, last})
			close(sender.replies) // 残った送信を終わらせる。
			x.Settle()
		}
	})
}

// answer は送っている途中のものに答える。
func (x *screenTest) answer(r reply) {
	x.sender.replies <- r
	x.Settle()
}

// send は送信して、送った内容を返す。
func (x *screenTest) send() domain.Request {
	x.T.Helper()
	n := len(x.sender.sent)
	x.Click("Send")
	if len(x.sender.sent) != n+1 {
		x.T.Fatalf("%d 件送った", len(x.sender.sent)-n)
	}
	x.answer(reply{res: domain.Response{Status: "200 OK", StatusCode: 200}})
	return x.sender.sent[n]
}

func TestRequest_Defaults(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Want("Send a request to see the response")
		want := domain.NewRequest()
		want.URL = "https://example.com"
		x.Fill("URL", want.URL)
		x.Key(0, ui.KeyEnter)
		x.answer(reply{})
		if got := x.sender.sent[0]; !sameRequest(&got, &want) {
			t.Errorf("%+v\nwant %+v", got, want)
		}
	})
}

// sameRequest は、空の行の nil と空のスライスを区別せずに比べる。
func sameRequest(a, b *domain.Request) bool {
	clean := func(r domain.Request) domain.Request {
		r.Headers, r.Params, r.Body.URLEncoded = append([]domain.Pair{}, r.Headers...), append([]domain.Pair{}, r.Params...), append([]domain.Pair{}, r.Body.URLEncoded...)
		r.Body.Form = append([]domain.FormRow{}, r.Body.Form...)
		return r
	}
	return reflect.DeepEqual(clean(*a), clean(*b))
}

// すべての項目が、読み込んだとおりに送られる。
func TestDraft_RoundTrip(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		want := domain.Request{
			Method: "PATCH", URL: "http://a", Doc: "# 説明",
			Headers: []domain.Pair{{Key: "h", Value: "1", Enabled: true}}, Params: []domain.Pair{{Key: "p", Value: "2"}},
			Body: domain.Body{
				Type: domain.BodyForm, JSON: "{}\n", Text: "日本", File: "f",
				URLEncoded: []domain.Pair{{Key: "u", Value: "3", Enabled: true}},
				Form:       []domain.FormRow{{Key: "k", Value: "v", File: "p", ContentType: "c", Kind: domain.FormFile, Enabled: true}},
			},
			Auth:     domain.Auth{Type: domain.AuthBasic, Username: "u", Password: "p", Token: "t"},
			Settings: domain.Settings{ProxyMode: domain.ProxyCustom, ProxyURL: "http://p", TimeoutSec: 3, MaxResponseMB: 4, DisableRedirects: true},
		}
		x.sc.draft.load(&want)
		x.Settle()
		if got := x.send(); !sameRequest(&got, &want) {
			t.Errorf("%+v\nwant %+v", got, want)
		}
		want.Settings.InsecureSkipVerify = true
		want.Method = "GET"
		x.sc.draft.load(&want)
		if got := x.sc.draft.request(); !sameRequest(&got, &want) {
			t.Errorf("読み直した後 %+v\nwant %+v", got, want)
		}
	})
}

func TestRequest_ParamsAndHeaders(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Choose("Method", "PUT")
		for _, noun := range []string{"Parameter", "Header"} {
			x.Click(map[string]string{"Parameter": "Params", "Header": "Headers"}[noun])
			for _, v := range []string{"1", "2", "3"} {
				x.Click("Add " + noun)
				x.Fill(noun+" "+v+" name", "k"+v)
				x.Fill(noun+" "+v+" value", "v"+v)
			}
			x.Click(noun + " 1 enabled")
			x.Click(noun + " 2 remove")
		}
		want := []domain.Pair{{Key: "k1", Value: "v1"}, {Key: "k3", Value: "v3", Enabled: true}}
		if got := x.send(); got.Method != http.MethodPut || !slices.Equal(got.Params, want) || !slices.Equal(got.Headers, want) {
			t.Errorf("%+v", got)
		}
		x.WantValue("Header 2 name", "k3") // 番号は詰まる。
	})
}

func TestRequest_Auth(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Click("Auth")
		x.Choose("Auth type", "Basic auth")
		x.Fill("Username", "alice")
		x.Fill("Password", "p@ss")
		x.Choose("Auth type", "Bearer token")
		x.Fill("Token", "secret")
		if x.Has("Username") {
			t.Error("使わない欄が残った")
		}
		if got, want := x.send().Auth, (domain.Auth{Type: domain.AuthBearer, Username: "alice", Password: "p@ss", Token: "secret"}); got != want {
			t.Errorf("%+v, want %+v", got, want)
		}
		x.Choose("Auth type", "Basic auth")
		x.WantValue("Username", "alice") // 切り替えても消えない。
		x.WantNot("p@ss")
	})
}

func TestRequest_Settings(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Click("Settings")
		x.Fill("Timeout (s)", "5")
		x.Fill("Max response (MB)", "3")
		x.Choose("Proxy mode", "Custom")
		x.Fill("Proxy URL", "http://proxy.local:8080")
		x.Click("Verify TLS certificate")
		x.Click("Disable redirects")
		want := domain.Settings{TimeoutSec: 5, MaxResponseMB: 3, ProxyMode: domain.ProxyCustom, ProxyURL: "http://proxy.local:8080", DisableRedirects: true}
		if got := x.send().Settings; got != want {
			t.Errorf("%+v, want %+v", got, want)
		}
		for text, invalid := range map[string]bool{"": false, "x": true, "0": true, "-1": true} {
			x.Fill("Timeout (s)", text)
			if got := x.Access("Timeout (s)").Invalid; got != invalid {
				t.Errorf("%q の Invalid = %t", text, got)
			}
			if got := x.sc.draft.request().Settings.TimeoutSec; got != 0 {
				t.Errorf("%q: %d 秒", text, got)
			}
		}
	})
}

func TestRequest_TextBodies(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Click("Body")
		x.Want("This request has no body")
		x.Choose("Body type", "Text")
		x.Click("Text body")
		x.Type("hello")
		x.Choose("Body type", "JSON")
		x.Click("JSON body")
		x.Type("[1, ]")
		if n := len(x.sc.draft.json.Diagnostics()); n != 0 {
			t.Errorf("入力の途中で %d 件の誤りを出した", n)
		}
		x.Advance(lintDelay)
		x.Settle()
		if n := len(x.sc.draft.json.Diagnostics()); n != 1 {
			t.Errorf("誤り %d 件", n)
		}
		got := x.send().Body
		if got.Type != domain.BodyJSON || got.JSON != "[1, ]" || got.Text != "hello" {
			t.Errorf("%+v", got)
		}
		x.Click("JSON body")
		x.Command("selectAll")
		x.Type("1")
		x.Advance(lintDelay)
		x.Settle()
		if n := len(x.sc.draft.json.Diagnostics()); n != 0 {
			t.Errorf("直しても %d 件の誤りが残った", n)
		}
		x.Click("JSON body")
		x.Key(ui.Cmd, ui.KeyEnter)
		x.Settle()
		if n := len(x.sender.sent); n != 2 || x.sender.sent[1].Body.JSON != "1" {
			t.Errorf("Ctrl+Enter で送ったもの %d 件", n)
		}
	})
}

// 変換中の文字は、確定するまで調べない。
func TestLintJSON_WaitsForComposition(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Click("Body")
		x.Choose("Body type", "JSON")
		x.Click("JSON body")
		x.Compose("に", len("に"))
		x.Advance(10 * lintDelay)
		x.Settle()
		if n := len(x.sc.draft.json.Diagnostics()); n != 0 {
			t.Errorf("変換中に %d 件の誤りを出した", n)
		}
		x.Type("日")
		x.Advance(lintDelay)
		x.Settle()
		if n := len(x.sc.draft.json.Diagnostics()); n != 1 {
			t.Errorf("確定した後の誤り %d 件", n)
		}
	})
}

// held は処理を溜めておく Runner。
type held []func()

func (h *held) Do(job func()) { *h = append(*h, job) }

// 前の本文を調べた結果が後から届いても、今の本文の結果を消さない。
func TestLintJSON_IgnoresLateResult(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		jobs := &held{}
		x.sc.runner = jobs
		x.Click("Body")
		x.Choose("Body type", "JSON")
		x.Click("JSON body")
		x.Advance(lintDelay)
		*jobs = nil // 空の本文の分
		for _, text := range []string{"tru", "e"} {
			x.Type(text)
			x.Advance(lintDelay)
		}
		if len(*jobs) != 2 {
			t.Fatalf("%d 回調べた", len(*jobs))
		}
		(*jobs)[1]()
		(*jobs)[0]()
		x.Settle()
		if n := len(x.sc.draft.json.Diagnostics()); n != 0 {
			t.Errorf("古い誤りを %d 件出した", n)
		}
	})
}

func TestAutoContentType(t *testing.T) {
	for want, row := range map[string]domain.FormRow{
		"Content-Type":     {Kind: domain.FormFile},
		"image/png":        {Kind: domain.FormFile, File: "/a/b.png"},
		"application/json": {Kind: domain.FormJSON},
	} {
		if got := autoContentType(loadFormRow(row)); got != want {
			t.Errorf("%+v: %q, want %q", row, got, want)
		}
	}
}

func TestRequest_FormAndFile(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Click("Body")
		x.Choose("Body type", "Form data")
		for range 3 {
			x.Click("Add Field")
		}
		x.Fill("Field 1 name", "t")
		x.Fill("Field 1 value", "text")
		x.Fill("Field 1 Content-Type", "text/csv")
		x.Fill("Field 2 name", "j")
		x.Choose("Field 2 type", "JSON")
		x.Fill("Field 2 value", "{")
		if !x.Access("Field 2 value").Invalid {
			t.Error("JSON の誤りを示さない")
		}
		x.Choose("Field 3 type", "File")
		x.Want("No file selected")
		x.Click("Field 3 browse") // やめると何も変わらない。
		x.Want("No file selected")
		x.files.path = "/home/me/photo.png"
		x.Click("Field 3 browse")
		x.Want("photo.png")
		x.WantNot("/home/me", "No file selected")
		x.Choose("Field 3 type", "Text") // 種類を往復しても、選んだものは残る。
		x.Choose("Field 3 type", "File")
		x.Want("photo.png")
		x.files.path = "" // 選び直すのをやめても、選んだものは残る。
		x.Click("Field 3 browse")
		x.Want("photo.png")
		x.files.err = errors.New("no portal")
		x.Click("Field 3 browse")
		x.Want("Failed to open the file dialog", "no portal", "photo.png")
		want := []domain.FormRow{
			{Key: "t", Value: "text", ContentType: "text/csv", Kind: domain.FormText, Enabled: true},
			{Key: "j", Value: "{", Kind: domain.FormJSON, Enabled: true},
			{File: "/home/me/photo.png", Kind: domain.FormFile, Enabled: true},
		}
		if got := x.send().Body; got.Type != domain.BodyForm || !slices.Equal(got.Form, want) {
			t.Errorf("%+v", got)
		}

		x.files.err, x.files.path = nil, "/tmp/data.bin"
		x.Choose("Body type", "File")
		x.Click("Body browse")
		x.Want("data.bin")
		if got := x.send().Body; got.Type != domain.BodyFile || got.File != "/tmp/data.bin" {
			t.Errorf("%+v", got)
		}
		x.Click("Body clear")
		x.Want("No file selected")
		x.Choose("Body type", "Form data")
		x.Want("photo.png")

		x.Choose("Body type", "Form URL encoded")
		x.Click("Add Field")
		x.Fill("Field 1 name", "a")
		if got := x.send().Body.URLEncoded; !slices.Equal(got, []domain.Pair{{Key: "a", Enabled: true}}) {
			t.Errorf("%+v", got)
		}
	})
}

// stored は破棄を記録する一時ファイル。
type stored struct{ discarded int }

func (*stored) SaveTo(string) error { return nil }
func (s *stored) Discard()          { s.discarded++ }

func TestSend_ResultAndCancel(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Fill("URL", "http://a")
		x.Click("Send")
		x.Want("Sending...")
		if x.Has("Send") {
			t.Error("送っている途中にもう一度送れる")
		}
		x.Click("URL")
		x.Key(0, ui.KeyEnter)
		x.Settle()
		if n := len(x.sender.sent); n != 1 {
			t.Errorf("%d 件送った", n)
		}
		body := &stored{}
		x.answer(reply{res: domain.Response{Status: "404 Not Found", StatusCode: 404, Size: 1536, Elapsed: 12 * time.Millisecond, Stored: body}})
		x.Want("404 Not Found", "1.5 KB", "12 ms")
		x.WantNot("Sending...")

		// 次を送ると、前のレスポンスを捨てる。取り消したら、待たずに次を送れる。
		x.Click("Send")
		if body.discarded != 1 {
			t.Errorf("前のレスポンスを %d 回捨てた", body.discarded)
		}
		x.WantNot("404")
		x.Click("Cancel")
		x.Want("the request was canceled")
		if x.sender.ctxs[1].Err() == nil {
			t.Error("送信に取り消しが伝わらない")
		}
		x.Click("Send")
		late := &stored{}
		x.answer(reply{res: domain.Response{Status: "200 late", Stored: late}}) // 取り消したものの応答。
		x.WantNot("late")
		if late.discarded != 1 {
			t.Errorf("取り消したレスポンスを %d 回捨てた", late.discarded)
		}
		x.Want("Sending...")
		x.answer(reply{err: errors.New("connection refused")})
		x.Want("connection refused")
	})
}

// 閉じたレスポンスの欄は、送ると開く。
func TestResponse_HideAndShow(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Click("Hide the response")
		x.WantNot("Send a request to see the response")
		x.Click("Show the response")
		x.Want("Send a request to see the response")
		x.Click("Hide the response")
		x.send()
		x.Want("200 OK")
	})
}

// 最も小さいウィンドウでも、すべての操作に手が届く。
func TestScreen_FitsSmallestWindow(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Resize(uitest.SmallestWidth, uitest.SmallestHeight)
		x.Settle()
		x.Fill("URL", "http://a")
		x.Click("Send")
		x.Click("Cancel")
		x.Click("Add Parameter")
		x.Click("Parameter 1 remove")
		for _, tab := range []string{"Headers", "Auth", "Settings", "Doc", "Body"} {
			x.Click(tab)
		}
		x.Choose("Body type", "Form data")
		x.Click("Add Field")
		x.Choose("Field 1 type", "File")
		x.files.path = "/a/a very long file name that does not fit.bin"
		x.Click("Field 1 browse")
		x.Click("Field 1 Content-Type")
		x.Click("Field 1 clear")
		x.Click("Field 1 remove")
		x.Click("Hide the response")
	})
}
