package httpinfra

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

func newClient(t *testing.T) *Client {
	t.Helper()
	c := NewClient(filepath.Join(t.TempDir(), "bodies")) // まだないディレクトリ。
	t.Cleanup(c.Close)
	return c
}

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

// serveBytes は body を返すサーバーを開く。
func serveBytes(t *testing.T, body []byte) string {
	t.Helper()
	return serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) })
}

func get(url string) domain.Request { return domain.Request{Method: http.MethodGet, URL: url} }

func do(t *testing.T, c *Client, req domain.Request) domain.Response {
	t.Helper()
	res, err := c.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestDo_RequestLineAndHeaders(t *testing.T) {
	var got *http.Request
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) { got = r })
	req := domain.Request{
		Method:  http.MethodDelete,
		URL:     " " + url + "/a%2Fb?z=1&bad=%zz&a=x+y ",
		Params:  []domain.Pair{{Key: "q", Value: "日 本", Enabled: true}, {Key: "a", Value: "2", Enabled: true}, {Key: "off", Value: "1"}},
		Headers: []domain.Pair{{Key: "X-A", Value: "1", Enabled: true}, {Key: "x-a", Value: "2", Enabled: true}, {Key: "X-Off", Value: "1"}, {Value: "x", Enabled: true}, {Key: "host", Value: "virtual.example", Enabled: true}},
	}
	do(t, newClient(t), req)
	// 書かれたクエリは、順番も書き方も変えない。
	if want := "/a%2Fb?z=1&bad=%zz&a=x+y&q=%E6%97%A5+%E6%9C%AC&a=2"; got.Method != http.MethodDelete || got.RequestURI != want {
		t.Errorf("%s %s, want DELETE %s", got.Method, got.RequestURI, want)
	}
	if v := got.Header.Values("X-A"); !slices.Equal(v, []string{"1", "2"}) || got.Header.Get("X-Off") != "" {
		t.Errorf("ヘッダー %v", got.Header)
	}
	if got.Host != "virtual.example" {
		t.Errorf("Host = %q", got.Host)
	}
}

func TestDo_Auth(t *testing.T) {
	var got []string
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) { got = r.Header.Values("Authorization") })
	c := newClient(t)
	for auth, want := range map[domain.Auth]string{
		{Type: domain.AuthNone, Token: "x"}:                         "typed",
		{Type: domain.AuthBasic, Username: "user", Password: "p:w"}: "Basic dXNlcjpwOnc=",
		{Type: domain.AuthBearer, Token: "tok"}:                     "Bearer tok",
	} {
		req := get(url)
		req.Auth = auth
		req.Headers = []domain.Pair{{Key: "Authorization", Value: "typed", Enabled: true}}
		do(t, c, req)
		if !slices.Equal(got, []string{want}) {
			t.Errorf("%s: %q, want %q", auth.Type, got, want)
		}
	}
}

func TestDo_Response(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header()["Set-Cookie"] = []string{"a=1", "b=2"}
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte{0x89, 0xff, 0})
	})
	res := do(t, newClient(t), get(url))
	if res.StatusCode != http.StatusTeapot || res.Status != "418 I'm a teapot" || res.ContentType() != "image/png" ||
		!slices.Equal(res.Header["Set-Cookie"], []string{"a=1", "b=2"}) ||
		string(res.Body) != "\x89\xff\x00" || res.Size != 3 || res.Stored != nil || res.Capped {
		t.Errorf("%+v", res)
	}
}

func TestDo_Redirects(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
		}
	})
	c := newClient(t)
	req := get(url + "/start")
	if res := do(t, c, req); res.StatusCode != http.StatusOK {
		t.Errorf("追ったときの状態 %d", res.StatusCode)
	}
	req.Settings.DisableRedirects = true
	if res := do(t, c, req); res.StatusCode != http.StatusFound || res.Header["Location"][0] != "/final" {
		t.Errorf("追わないときの応答 %+v", res)
	}
}

func TestDo_Errors(t *testing.T) {
	short := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("partial"))
	})
	c := newClient(t)
	if _, err := c.Do(t.Context(), get("http://[::1")); err == nil || !strings.Contains(err.Error(), "invalid URL") {
		t.Errorf("読めない URL: %v", err)
	}
	if _, err := c.Do(t.Context(), get(short)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("途中で切れた本文: %v", err)
	}
}

// 時間切れと取り消しは、応答を待つ間でも、本文を読む間でも、一時ファイルに書く間でも、同じエラーになる。
func TestDo_TimeoutAndCancel(t *testing.T) {
	for name, sent := range map[string]int{"応答の前": -1, "本文の途中": 10, "一時ファイルに書く途中": 1<<20 + 10} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			arrived := make(chan struct{}, 2)
			url := serve(t, func(w http.ResponseWriter, r *http.Request) {
				if sent >= 0 {
					_, _ = w.Write(make([]byte, sent))
					_ = http.NewResponseController(w).Flush()
				}
				arrived <- struct{}{}
				<-r.Context().Done()
			})
			c := newClient(t)
			req := get(url)
			req.Settings = domain.Settings{TimeoutSec: 1, MaxResponseMB: 1}
			if _, err := c.Do(t.Context(), req); err == nil || err.Error() != "request timed out after 1s" {
				t.Errorf("時間切れ: %v", err)
			}
			<-arrived
			ctx, cancel := context.WithCancel(t.Context())
			go func() {
				<-arrived
				cancel()
			}()
			req.Settings.TimeoutSec = 30
			if _, err := c.Do(ctx, req); !errors.Is(err, context.Canceled) {
				t.Errorf("取り消し: %v", err)
			}
			if left := leftovers(t, c); len(left) != 0 {
				t.Errorf("一時ファイルが残った: %v", left)
			}
		})
	}
}

func TestTransport_Reuse(t *testing.T) {
	c := newClient(t)
	transport := func(s domain.Settings) *http.Transport {
		tr, err := c.transport(&s)
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	base := transport(domain.Settings{ProxyMode: domain.ProxyNone})
	if base.Proxy != nil || base != transport(domain.Settings{ProxyMode: domain.ProxyNone, ProxyURL: "unused", TimeoutSec: 5, DisableRedirects: true}) {
		t.Error("動きの同じ設定で使い回さない")
	}
	insecure := transport(domain.Settings{ProxyMode: domain.ProxyNone, InsecureSkipVerify: true})
	if insecure == base || !insecure.TLSClientConfig.InsecureSkipVerify {
		t.Error("証明書の設定が反映されない")
	}
	if transport(domain.Settings{ProxyMode: domain.ProxySystem}).Proxy == nil {
		t.Error("システムのプロキシを使わない")
	}
	for i := range maxTransports + 1 {
		transport(domain.Settings{ProxyMode: domain.ProxyCustom, ProxyURL: fmt.Sprintf("http://p%d", i)})
	}
	if n := len(c.transports); n > maxTransports {
		t.Errorf("%d 個もためた", n)
	}
	if _, err := c.transport(&domain.Settings{ProxyMode: domain.ProxyCustom}); err == nil {
		t.Error("空のプロキシで直結した")
	}
}

func TestDo_ProxyAndTLS(t *testing.T) {
	var seen atomic.Value
	proxy := serve(t, func(_ http.ResponseWriter, r *http.Request) { seen.Store(r.RequestURI) })
	c := newClient(t)
	req := get("http://behind.example/x")
	req.Settings = domain.Settings{ProxyMode: domain.ProxyCustom, ProxyURL: proxy}
	do(t, c, req)
	if seen.Load() != "http://behind.example/x" {
		t.Errorf("プロキシに届いたもの: %v", seen.Load())
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)
	srv.Config.ErrorLog = nil
	if _, err := c.Do(t.Context(), get(srv.URL)); err == nil {
		t.Error("信頼できない証明書を受け入れた")
	}
	req = get(srv.URL)
	req.Settings.InsecureSkipVerify = true
	do(t, c, req)
}

// 接続は使い回す。
func TestDo_KeepsConnection(t *testing.T) {
	var addrs []string
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		addrs = append(addrs, r.RemoteAddr)
		_, _ = w.Write([]byte("ok"))
	})
	c := newClient(t)
	for range 3 {
		do(t, c, get(url))
	}
	if len(slices.Compact(addrs)) != 1 {
		t.Errorf("接続 %v", addrs)
	}
}

// leftovers は c の一時ファイルの名前を返す。
func leftovers(t *testing.T, c *Client) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(c.bodies.dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

func TestDo_LargeBody(t *testing.T) {
	const mb = 1 << 20
	body := bytes.Repeat([]byte("0123456789abcdef"), mb*3/16)
	for name, tc := range map[string]struct {
		size, limit int
		stored      int // 一時ファイルの大きさ。0 なら作らない。
		capped      bool
	}{
		"上限ちょうど":         {mb, 4 * mb, 0, false},
		"1 バイト超える":       {mb + 1, 4 * mb, mb + 1, false},
		"受け取る上限ちょうど":     {2 * mb, 2 * mb, 2 * mb, false},
		"受け取る上限を超える":     {2*mb + 1, 2 * mb, 2 * mb, true},
		"受け取る上限が表示と同じ":   {2 * mb, mb, mb, true},
		"受け取る上限が表示より小さい": {mb, mb / 2, mb / 2, true},
	} {
		t.Run(name, func(t *testing.T) {
			c := newClient(t)
			c.bodies.limit = int64(tc.limit)
			req := get(serveBytes(t, body[:tc.size]))
			req.Settings.MaxResponseMB = 1
			res := do(t, c, req)
			if want := body[:min(tc.size, mb, tc.limit)]; !bytes.Equal(res.Body, want) || res.Capped != tc.capped {
				t.Errorf("本文 %d バイト, Capped %v; want %d, %v", len(res.Body), res.Capped, len(want), tc.capped)
			}
			if tc.stored == 0 {
				if res.Stored != nil || len(leftovers(t, c)) != 0 {
					t.Error("要らない一時ファイルを作った")
				}
				return
			}
			dst := filepath.Join(t.TempDir(), "saved")
			if err := res.Stored.SaveTo(dst); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(dst); !bytes.Equal(got, body[:tc.stored]) || res.Size != int64(tc.stored) {
				t.Errorf("保存した %d バイト, Size %d; want %d", len(got), res.Size, tc.stored)
			}
			res.Stored.Discard()
			if left := leftovers(t, c); len(left) != 0 {
				t.Errorf("破棄しても残った: %v", left)
			}
		})
	}
}

// waitFor は cond を満たすまで待つ。net/http は Do が戻った後に本文を閉じることがある。
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}
