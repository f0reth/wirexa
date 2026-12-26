package httpui

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
	"github.com/f0reth/Wirexa/internal/presentation/uitest"
)

func response(contentType, body string) domain.Response {
	return domain.Response{
		Status: "200 OK", StatusCode: 200, Size: int64(len(body)), Body: []byte(body),
		Header: map[string][]string{"Content-Type": {contentType}},
	}
}

// receive は送信して res を受け取る。
func (x *screenTest) receive(res domain.Response) {
	x.T.Helper()
	x.Click("Send")
	x.answer(reply{res: res})
}

// wantBody は、本文の欄に texts がどれも出ていることを確かめる。
func (x *screenTest) wantBody(texts ...string) {
	x.T.Helper()
	x.Access("Response body text")
	got := x.sc.result.Peek().body.view.Buffer.String()
	for _, text := range texts {
		if !strings.Contains(got, text) {
			x.T.Errorf("本文に %q がない: %q", text, got)
		}
	}
}

func pngOf(t *testing.T, w, h int) string {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.Black})); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestResponse_JSON(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.receive(response("application/json; charset=utf-8", `{"id":12345678901234567890,"<b>名前</b>":"\u003ca\u003e"}`))
		// 数値も文字も、受け取ったとおりに見せる。
		want := "{\n  \"id\": 12345678901234567890,\n  \"<b>名前</b>\": \"\\u003ca\\u003e\"\n}"
		x.wantBody(want)
		x.Click("Copy body")
		if got := x.Clipboard(); got != want {
			t.Errorf("コピーしたもの %q", got)
		}
		x.Click("Response body text")
		x.Type("x")
		if got := x.sc.result.Peek().body.view.Buffer.String(); got != want {
			t.Error("レスポンスを書き換えられる")
		}
	})
}

func TestResponse_EmptyAndHeaders(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		res := domain.Response{Status: "204 No Content", StatusCode: 204, Header: map[string][]string{"Set-Cookie": {"a=1", "b=2"}, "Date": {"today"}}}
		x.receive(res)
		x.Want("204 No Content", "0 B", "No response body")
		x.WantNot("Save body...", "Copy body")
		x.Click("Response headers")
		x.Want("a=1", "b=2", "today")
		texts := x.Texts()
		if slices.Index(texts, "Date") > slices.Index(texts, "Set-Cookie") {
			t.Errorf("名前の順に並んでいない: %q", texts)
		}
		x.receive(res) // 見ているタブは、次のレスポンスでも変わらない。
		x.Want("a=1")
	})
}

func TestResponse_Image(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.receive(response("image/png", pngOf(t, 2, 2)))
		if !x.Has("Response image") {
			t.Errorf("画像がない: %q", x.Texts())
		}
		x.WantNot("Copy body")
		x.receive(response("image/png", "\xff broken"))
		if x.Has("Response image") {
			t.Error("壊れた画像を表示した")
		}
		x.wantBody("ff 20 62 72")
	})
}

// 小さなファイルが巨大な画像に展開されて、メモリを使い切ることを防ぐ。
func TestDecodeImage_RejectsHuge(t *testing.T) {
	if decodeImage([]byte(pngOf(t, 8192, 8193))) != nil {
		t.Error("大きすぎる画像を展開した")
	}
}

func TestResponse_BinaryAndSave(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.receive(response("application/pdf", "\x00\x01\x02\xffA"))
		x.wantBody("00 01 02 ff 41", "....A")
		x.WantNot("Copy body")
		x.Click("Save body...") // やめる。
		if x.files.name != "response.pdf" || len(x.sender.saved) != 0 {
			t.Errorf("name = %q, saved = %q", x.files.name, x.sender.saved)
		}
		x.files.path = "/home/me/out.pdf"
		x.Click("Save body...")
		if want := []string{"/home/me/out.pdf: \x00\x01\x02\xffA"}; !slices.Equal(x.sender.saved, want) {
			t.Errorf("%q", x.sender.saved)
		}
		x.Want("Saved out.pdf")
		x.sender.saveErr = errors.New("disk is full")
		x.Click("Save body...")
		x.Want("Failed to save the response", "disk is full")
		x.files.err = errors.New("no portal")
		x.Click("Save body...")
		x.Want("no portal")
	})
}

func TestResponse_Truncated(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		res := response("application/json", `{"partial": "日`[:14])
		res.Stored, res.Size = &stored{}, 2048
		x.receive(res)
		x.Want("Only the first 14 B of 2.0 KB is shown.")
		if got := x.sc.result.Peek().body.view.Buffer.String(); got != `{"partial": "` {
			t.Errorf("%q", got)
		}
		x.WantNot("Copy body") // 途中までの本文を、全文のようにコピーさせない。
		res.Capped = true
		x.receive(res)
		x.Want("The saved file will be incomplete too.")
	})
}

func TestNewBody(t *testing.T) {
	big := strings.Repeat("\xff", maxHex+1)
	for _, tc := range []struct{ name, contentType, body, text, language, note string }{
		{name: "壊れた JSON", contentType: "application/json", body: "{a", text: "{a", language: "JSON"},
		{name: "JSON の派生", contentType: "application/problem+json", body: "[1]", text: "[\n  1\n]", language: "JSON"},
		{name: "HTML", contentType: "text/html", body: "<p>", text: "<p>", language: "HTML"},
		{name: "種類なし", body: "a\r\nb", text: "a\r\nb"},
		{name: "NUL を含む", contentType: "text/plain", body: "a\x00"},
		{name: "大きなバイナリ", body: big, note: "Only the first 64.0 KB is shown."},
	} {
		res := response(tc.contentType, tc.body)
		b := newBody(&res)
		language := ""
		if l := b.view.Buffer.Language(); l != nil {
			language = l.Name
		}
		if b.text != tc.text || b.note != tc.note || !strings.EqualFold(language, tc.language) {
			t.Errorf("%s: text = %q, note = %q, language = %q", tc.name, b.text, b.note, language)
		}
	}
}

func TestTrimPartialRune(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "a": "a", "日": "日", "a\xe6": "a", "a\xe6\x97": "a", "a\xf0\x9f\x98": "a", "a\xff": "a\xff", "\x80\x80\x80\x80": "\x80\x80\x80\x80",
	} {
		if got := string(trimPartialRune([]byte(in))); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"": "response", "text/csv; charset=utf-8": "response.csv", "image/jpeg": "response.jpg", "application/hal+json": "response.json", "x/y": "response",
	} {
		if got := fileName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestStatusColor(t *testing.T) {
	for code, want := range map[int]s.Color{
		101: s.Palette.Text, 200: s.Palette.Success, 299: s.Palette.Success, 304: s.Palette.Text, 400: s.Palette.Danger, 503: s.Palette.Danger,
	} {
		if got := statusColor(code); got != want {
			t.Errorf("%d: %v", code, got)
		}
	}
}

// 最も小さいウィンドウでも、すべての操作に手が届く。
func TestResponse_FitsSmallestWindow(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Resize(uitest.SmallestWidth, uitest.SmallestHeight)
		x.Settle()
		x.receive(response("text/plain", "hello"))
		x.Click("Save body...")
		x.Click("Copy body")
		x.Click("Response headers")
		x.Want("text/plain")
	})
}
