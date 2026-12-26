package httpinfra

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// fakeFile はメモリ上の fileSource。
type fakeFile struct {
	fs.FileInfo // 使わないメソッドのため。
	readErr     error
	data        []byte
	size        int64 // 開いた時点の大きさ。
	mode        fs.FileMode
	// changeAt 回目からの Stat は、更新時刻が変わっている。0 なら変わらない。
	changeAt int32
	stats    atomic.Int32
	closes   atomic.Int32
}

func newFakeFile(data string) *fakeFile { return &fakeFile{data: []byte(data), size: int64(len(data))} }

func (f *fakeFile) ReadAt(p []byte, off int64) (int, error) {
	if f.readErr != nil {
		return 0, f.readErr
	}
	return bytes.NewReader(f.data).ReadAt(p, off)
}

func (f *fakeFile) Close() error {
	f.closes.Add(1)
	return nil
}

func (f *fakeFile) Stat() (fs.FileInfo, error) {
	n := f.stats.Add(1)
	return fakeInfo{f: f, changed: f.changeAt > 0 && n >= f.changeAt}, nil
}

type fakeInfo struct {
	fs.FileInfo
	f       *fakeFile
	changed bool
}

func (i fakeInfo) Size() int64       { return i.f.size }
func (i fakeInfo) Mode() fs.FileMode { return i.f.mode }
func (i fakeInfo) ModTime() time.Time {
	if i.changed {
		return time.Unix(2, 0)
	}
	return time.Unix(1, 0)
}

// useFiles は c が開くファイルを files に差し替える。
func useFiles(c *Client, files map[string]*fakeFile) {
	c.open = func(path string) (fileSource, error) {
		if f, ok := files[path]; ok {
			return f, nil
		}
		return nil, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
	}
}

func fileBody(path string) domain.Body { return domain.Body{Type: domain.BodyFile, File: path} }

func formBody(rows ...domain.FormRow) domain.Body {
	for i := range rows {
		rows[i].Enabled = true
	}
	return domain.Body{Type: domain.BodyForm, Form: rows}
}

func fileRow(key, path string) domain.FormRow {
	return domain.FormRow{Key: key, Kind: domain.FormFile, File: path}
}

func post(url string, body domain.Body) domain.Request {
	return domain.Request{Method: http.MethodPost, URL: url, Body: body}
}

func writeFile(t *testing.T, name, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDo_Bodies(t *testing.T) {
	var got string
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if r.ContentLength != int64(len(data)) || len(r.TransferEncoding) > 0 {
			t.Errorf("Content-Length %d, 本文 %d バイト, %v", r.ContentLength, len(data), r.TransferEncoding)
		}
		got = r.Header.Get("Content-Type") + "|" + string(data)
	})
	c := newClient(t)
	all := domain.Body{
		JSON: `{"a":1}`, Text: "日本", File: writeFile(t, "a.json", "file"),
		URLEncoded: []domain.Pair{{Key: "k", Value: "v v", Enabled: true}},
	}
	with := func(kind domain.BodyType) domain.Body {
		b := all
		b.Type = kind
		return b
	}
	for _, tc := range []struct {
		body domain.Body
		want string
	}{
		{with(domain.BodyNone), "|"},
		{with(domain.BodyJSON), `application/json|{"a":1}`},
		{with(domain.BodyText), "text/plain|日本"},
		{with(domain.BodyURLEncoded), "application/x-www-form-urlencoded|k=v+v"},
		{with(domain.BodyFile), "application/json|file"},
		{domain.Body{Type: domain.BodyJSON}, "application/json|"},
		{domain.Body{Type: domain.BodyFile}, "|"}, // ファイルを選んでいない。
		{fileBody(writeFile(t, "empty", "")), "application/octet-stream|"},
	} {
		do(t, c, post(url, tc.body))
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.body.Type, got, tc.want)
		}
	}

	req := post(url, with(domain.BodyJSON))
	req.Headers = []domain.Pair{{Key: "content-type", Value: "application/ld+json", Enabled: true}}
	do(t, c, req)
	if got != `application/ld+json|{"a":1}` {
		t.Errorf("入力した Content-Type を使わない: %q", got)
	}
	req.Body = formBody(domain.FormRow{Key: "a", Value: "1"})
	do(t, c, req)
	if !strings.HasPrefix(got, "multipart/form-data; boundary=") {
		t.Errorf("boundary が失われた: %q", got)
	}
}

type part struct{ name, filename, contentType, body string }

func TestBuildBody_Form(t *testing.T) {
	c := newClient(t)
	useFiles(c, map[string]*fakeFile{
		`d/資料 "a".json`: newFakeFile(`{"from":"file"}`),
		"d/b":           newFakeFile("\x00\r\n--x\r\n"),
		"d/empty.txt":   newFakeFile(""),
	})
	b := formBody(
		domain.FormRow{Key: "z", Value: "日本", Kind: domain.FormText},
		fileRow("f", `d/資料 "a".json`),
		domain.FormRow{Key: `we"ird`, Value: "{}", Kind: domain.FormJSON},
		domain.FormRow{Key: "off"},
		domain.FormRow{Value: "キーのない行"},
		fileRow("unselected", ""),
		domain.FormRow{Key: "b", Kind: domain.FormFile, File: "d/b", ContentType: "image/png", Value: "使わない"},
		fileRow("b", "d/empty.txt"),
		domain.FormRow{Key: "csv", Value: "1,2", Kind: domain.FormText, ContentType: "text/csv"},
		domain.FormRow{Key: "a\r\nX-Evil: 1", Kind: domain.FormText},
	)
	b.Form[3].Enabled = false
	body, contentType, err := c.buildBody(&b)
	if err != nil {
		t.Fatal(err)
	}
	defer body.release()
	r, err := body.reader()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil || int64(len(data)) != body.length {
		t.Fatalf("%d バイト (長さは %d), %v", len(data), body.length, err)
	}
	_, params, _ := mime.ParseMediaType(contentType)
	var got []part
	for mr := multipart.NewReader(bytes.NewReader(data), params["boundary"]); ; {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		text, _ := io.ReadAll(p)
		got = append(got, part{p.FormName(), p.FileName(), p.Header.Get("Content-Type"), string(text)})
	}
	want := []part{
		{"z", "", "", "日本"},
		{"f", `資料 "a".json`, "application/json", `{"from":"file"}`},
		{`we"ird`, "", "application/json", "{}"},
		{"b", "b", "image/png", "\x00\r\n--x\r\n"},
		{"b", "empty.txt", domain.FileContentType("a.txt"), ""},
		{"csv", "", "text/csv", "1,2"},
		{"a%0D%0AX-Evil: 1", "", "", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("%q\nwant %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %q, want %q", i, got[i], want[i])
		}
	}
}

// 送れないファイルは、どの行の何というファイルかを示し、パスを出さず、リクエストも送らない。
func TestDo_FileErrors(t *testing.T) {
	var hits atomic.Int32
	url := serve(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	c := newClient(t)
	dir := newFakeFile("")
	dir.mode = fs.ModeDir
	opened := newFakeFile("x")
	denied := errors.New("denied")
	useFiles(c, map[string]*fakeFile{"secret/dir": dir, "secret/ok": opened})
	open := c.open
	c.open = func(path string) (fileSource, error) {
		if path == "secret/denied" {
			return nil, &fs.PathError{Op: "open", Path: path, Err: denied}
		}
		return open(path)
	}
	for _, tc := range []struct {
		body domain.Body
		want error
		text string
	}{
		{fileBody("secret/gone"), domain.ErrFileNotFound, "gone: "},
		{fileBody("secret/dir"), domain.ErrFileUnavailable, "dir: "},
		{fileBody("secret/denied"), domain.ErrFileUnavailable, "denied: "},
		{formBody(fileRow("first", "secret/ok"), fileRow("second", "secret/gone")), domain.ErrFileNotFound, `gone (field "second"): `},
	} {
		_, err := c.Do(t.Context(), post(url, tc.body))
		if !errors.Is(err, tc.want) || !strings.HasPrefix(err.Error(), tc.text) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%v, want %q %v", err, tc.text, tc.want)
		}
	}
	if hits.Load() != 0 || opened.closes.Load() != 1 || dir.closes.Load() != 1 {
		t.Errorf("届いた %d 件, 閉じた回数 %d と %d", hits.Load(), opened.closes.Load(), dir.closes.Load())
	}
}

// 送る途中でファイルが読めなくなったり変わったりしたら、最後まで送らずに、その理由を返す。
func TestDo_FileFailsWhileSending(t *testing.T) {
	const size = 100_000
	for name, tc := range map[string]struct {
		change func(*fakeFile)
		want   error
	}{
		"読めない": {func(f *fakeFile) { f.readErr = &fs.PathError{Path: "secret", Err: errors.New("device error")} }, domain.ErrFileUnavailable},
		"変わった": {func(f *fakeFile) { f.changeAt = 2 }, domain.ErrFileChanged},
		"縮んだ":  {func(f *fakeFile) { f.data = f.data[:10] }, domain.ErrFileChanged},
	} {
		for _, h2 := range []bool{false, true} {
			t.Run(name+map[bool]string{false: " HTTP/1.1", true: " HTTP/2"}[h2], func(t *testing.T) {
				t.Parallel()
				complete := make(chan bool, 1)
				srv := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					n, err := io.Copy(io.Discard, r.Body)
					complete <- err == nil && n == size
				}))
				srv.EnableHTTP2 = h2
				srv.StartTLS()
				t.Cleanup(srv.Close)
				c := newClient(t)
				f := newFakeFile(strings.Repeat("x", size))
				tc.change(f)
				useFiles(c, map[string]*fakeFile{"a.bin": f})
				req := post(srv.URL, formBody(fileRow("k", "a.bin")))
				req.Settings.InsecureSkipVerify = true
				_, err := c.Do(t.Context(), req)
				if !errors.Is(err, tc.want) || !strings.HasPrefix(err.Error(), `a.bin (field "k")`) || strings.Contains(err.Error(), "secret") {
					t.Errorf("%v, want %v", err, tc.want)
				}
				select {
				case ok := <-complete:
					if ok {
						t.Error("サーバーが本文を最後まで受け取った")
					}
				case <-time.After(time.Second): // 本文を送る前に切れた。
				}
				waitFor(t, "ファイルが閉じられない", func() bool { return f.closes.Load() == 1 })
			})
		}
	}
}

// 307 では、開き直さずに同じ内容を送り直す。その間にファイルが変わっていれば送り直さない。
func TestDo_ResendsOnRedirect(t *testing.T) {
	var final atomic.Value
	var hits atomic.Int32
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusTemporaryRedirect)
			return
		}
		hits.Add(1)
		final.Store(string(data))
	})
	content := strings.Repeat("x", 100_000)
	for changeAt, want := range map[int32]string{0: content, 3: ""} { // Stat は、開いたとき、送り終えるとき、送り直す前の順。
		final.Store("")
		hits.Store(0)
		c := newClient(t)
		f := newFakeFile(content)
		f.changeAt = changeAt
		useFiles(c, map[string]*fakeFile{"a": f})
		_, err := c.Do(t.Context(), post(url+"/start", fileBody("a")))
		if (want == "") != errors.Is(err, domain.ErrFileChanged) || final.Load() != want {
			t.Errorf("届いた内容が違う (%d バイトのはず): %v", len(want), err)
		}
		if (want == "") != (hits.Load() == 0) {
			t.Errorf("送り直した回数 %d", hits.Load())
		}
		waitFor(t, "ファイルが閉じられない", func() bool { return f.closes.Load() == 1 })
	}
}

// リーダーが残っている間はファイルを閉じず、すべて手放したら 1 回だけ閉じる。
func TestRequestBody_ClosesOnce(t *testing.T) {
	c := newClient(t)
	f := newFakeFile("abc")
	useFiles(c, map[string]*fakeFile{"a": f})
	b := fileBody("a")
	body, _, err := c.buildBody(&b)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := body.reader()
	second, _ := body.getBody()
	body.release()
	buf := make([]byte, 2)
	_, _ = first.Read(buf) // 位置は混ざらない。
	if data, err := io.ReadAll(second); err != nil || string(data) != "abc" {
		t.Errorf("%q, %v", data, err)
	}
	_ = first.Close()
	_ = first.Close()
	if n := f.closes.Load(); n != 0 {
		t.Fatalf("読んでいる途中で閉じた (%d)", n)
	}
	_ = second.Close()
	if n := f.closes.Load(); n != 1 {
		t.Errorf("閉じた回数 %d", n)
	}
	if _, err := body.reader(); err == nil {
		t.Error("閉じた後に読めてしまう")
	}
}

// 大きなファイルをメモリに載せない。
func TestDo_DoesNotBufferFile(t *testing.T) {
	const size = 64 << 20
	path := writeFile(t, "large.bin", "")
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
	var got atomic.Int64
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		got.Store(n)
	})
	c := newClient(t)
	for _, body := range []domain.Body{fileBody(path), formBody(fileRow("f", path))} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		do(t, c, post(url, body))
		runtime.ReadMemStats(&after)
		if alloc := after.TotalAlloc - before.TotalAlloc; got.Load() < size || alloc > size/4 {
			t.Errorf("%s: %d バイト届き、%d バイト割り当てた", body.Type, got.Load(), alloc)
		}
	}
}
