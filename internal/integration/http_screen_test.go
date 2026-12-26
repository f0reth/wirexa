//go:build integration

package integration

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	httpapp "github.com/f0reth/Wirexa/internal/application/http"
	"github.com/f0reth/Wirexa/internal/application/serial"
	httpinfra "github.com/f0reth/Wirexa/internal/infrastructure/http"
	"github.com/f0reth/Wirexa/internal/infrastructure/store"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	httpui "github.com/f0reth/Wirexa/internal/presentation/http"
	"github.com/f0reth/Wirexa/internal/presentation/uitest"
	"github.com/f0reth/Wirexa/internal/testutil"
)

// lastRequest は、開いていたリクエストを DB に保存する。
type lastRequest struct {
	t  *testing.T
	st *store.Store
}

func (l lastRequest) Load() (string, error) {
	id, _, err := l.st.Setting(l.t.Context(), "last")
	return id, err
}

func (l lastRequest) Save(id string) error { return l.st.SetSetting(l.t.Context(), "last", id) }

// pickedFiles はどのダイアログでも同じパスを選ぶ。
type pickedFiles struct{ path string }

func (f *pickedFiles) Open() (string, error)       { return f.path, nil }
func (f *pickedFiles) Save(string) (string, error) { return f.path, nil }

// openHTTP は dir のデータでアプリを起動したときの HTTP の画面を作る。quit は終了をまねる。
func openHTTP(t *testing.T, dir string, files *pickedFiles) (x *screen, quit func()) {
	t.Helper()
	st, _, err := store.Open(t.Context(), dir, testutil.NoopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	client := httpinfra.NewClient(filepath.Join(dir, "http"))
	requests := httpapp.NewRequests(client, testutil.NoopLogger{})
	saver := &serial.Queue{}
	sc := httpui.New(requests, files, httpui.Stores{Nodes: httpapp.NewNodes(st.HTTPNodes()), Last: lastRequest{t, st}}, async.Go{}, saver)
	x = &screen{uitest.New(sc.Sidebar, sc.Main), t}
	x.Frame()
	return x, func() {
		sc.Save()
		if !saver.Flush(mqttWait) || !requests.Shutdown(mqttWait) {
			t.Error("終わらない")
		}
		client.Close()
		if err := st.Close(); err != nil {
			t.Error(err)
		}
	}
}

func (x *screen) choose(name, option string) {
	x.t.Helper()
	x.press(name, option)
	x.Advance(time.Second)
}

// waitValue は name の欄が value になるまで待つ。
func (x *screen) waitValue(name, value string) {
	x.t.Helper()
	got := ""
	for end := time.Now().Add(mqttWait); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		x.Frame()
		for _, a := range x.AccessAll() {
			if a.Name == name && a.Focusable {
				got = a.Value
			}
		}
		if got == value {
			return
		}
	}
	x.t.Fatalf("%s = %q, want %q", name, got, value)
}

// 作る、編集する、ファイルを送る、終了する、もう一度起動して送る、までを本物でつないで確かめる。
func TestHTTPScreen_SendFileAcrossRestart(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Got", r.Method+" "+string(data))
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()
	dir := t.TempDir()
	files := &pickedFiles{filepath.Join(t.TempDir(), "送信 データ.txt")}
	if err := os.WriteFile(files.path, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}

	x, quit := openHTTP(t, dir, files)
	x.press("New Request")
	for end := time.Now().Add(mqttWait); x.HasText("No requests yet") && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		x.Frame()
	}
	x.Advance(100 * time.Millisecond) // 名前の入力が始まる。
	x.Command("selectAll")
	x.Type("アップロード")
	x.Key(0, ui.KeyEnter)
	x.wait("アップロード")
	x.choose("Method", "POST")
	x.fill("URL", server.URL)
	x.press("Body")
	x.choose("Body type", "File")
	x.press("Body browse")
	x.wait("送信 データ.txt")
	x.press("Send")
	x.wait("201 Created")
	x.press("Response headers")
	x.wait("POST first")
	quit() // 自動保存を待たずに終了する。

	if err := os.WriteFile(files.path, []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}
	x, quit = openHTTP(t, dir, files)
	x.wait("アップロード")
	x.waitValue("URL", server.URL)
	x.press("Send")
	x.wait("201 Created")
	x.press("Response headers")
	x.wait("POST second")

	// ファイルがなくなっていたら、どのファイルかを知らせる。
	if err := os.Remove(files.path); err != nil {
		t.Fatal(err)
	}
	x.press("Send")
	x.wait("送信 データ.txt")
	x.wait("the file no longer exists")
	quit()
}
