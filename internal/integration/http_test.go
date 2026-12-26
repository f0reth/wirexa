//go:build integration

package integration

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
	"sync"
	"testing"
	"time"

	httpapp "github.com/f0reth/Wirexa/internal/application/http"
	httpdomain "github.com/f0reth/Wirexa/internal/domain/http"
	httpinfra "github.com/f0reth/Wirexa/internal/infrastructure/http"
	"github.com/f0reth/Wirexa/internal/testutil"
)

// newHTTP は dir に一時ファイルを置く、送信のサービスを作る。
func newHTTP(t *testing.T, dir string) (*httpapp.Requests, *httpinfra.Client) {
	t.Helper()
	client := httpinfra.NewClient(dir)
	s := httpapp.NewRequests(client, testutil.NoopLogger{})
	t.Cleanup(func() {
		if !s.Shutdown(5 * time.Second) {
			t.Error("送信が終わらない")
		}
		client.Close()
	})
	return s, client
}

func httpServer(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func tempFiles(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return len(entries)
}

// 並行して送っても応答が入れ替わらず、1 つを取り消しても他は続く。
func TestHTTP_ParallelAndCancel(t *testing.T) {
	arrived := make(chan struct{})
	url := httpServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wait" {
			close(arrived)
			<-r.Context().Done()
			return
		}
		_, _ = io.Copy(w, r.Body)
	})
	s, _ := newHTTP(t, t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	canceled := make(chan error, 1)
	go func() {
		_, err := s.Send(ctx, httpdomain.Request{Method: http.MethodGet, URL: url + "/wait"})
		canceled <- err
	}()
	<-arrived
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			text := fmt.Sprint("body ", i)
			res, err := s.Send(t.Context(), httpdomain.Request{
				Method: http.MethodPost, URL: url, Body: httpdomain.Body{Type: httpdomain.BodyText, Text: text},
			})
			if err != nil || string(res.Body) != text {
				t.Errorf("%q, %v; want %q", res.Body, err, text)
			}
		})
	}
	wg.Wait()
	select {
	case err := <-canceled:
		t.Fatalf("取り消す前に終わった: %v", err)
	default:
	}
	cancel()
	if err := <-canceled; !errors.Is(err, context.Canceled) {
		t.Errorf("%v, want context.Canceled", err)
	}
}

func TestHTTP_UnreachableServer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	s, _ := newHTTP(t, t.TempDir())
	if _, err := s.Send(t.Context(), httpdomain.Request{Method: http.MethodGet, URL: srv.URL}); err == nil {
		t.Error("閉じたサーバーから応答があった")
	}
}

// 選んだファイルをフォームで送り、大きな応答の全文を保存して破棄する。
func TestHTTP_UploadAndSaveLargeResponse(t *testing.T) {
	content := bytes.Repeat([]byte("0123456789abcdef"), 3<<16) // 3 MB
	url := httpServer(t, func(w http.ResponseWriter, r *http.Request) {
		f, header, err := r.FormFile("upload")
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		w.Header().Set("X-Name", header.Filename)
		_, _ = io.Copy(w, f)
	})
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "資料.bin")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ := newHTTP(t, dir)
	res, err := s.Send(t.Context(), httpdomain.Request{
		Method: http.MethodPost, URL: url,
		Body: httpdomain.Body{Type: httpdomain.BodyForm, Form: []httpdomain.FormRow{
			{Key: "upload", Kind: httpdomain.FormFile, File: path, Enabled: true},
		}},
		Settings: httpdomain.Settings{MaxResponseMB: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Header["X-Name"][0] != "資料.bin" || !bytes.Equal(res.Body, content[:1<<20]) || res.Size != int64(len(content)) || res.Stored == nil {
		t.Fatalf("名前 %q, 本文 %d バイト, 全体 %d バイト", res.Header["X-Name"], len(res.Body), res.Size)
	}
	dst := filepath.Join(t.TempDir(), "saved.bin")
	if err := s.SaveBody(&res, dst); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(dst); err != nil || !bytes.Equal(got, content) {
		t.Errorf("保存した内容が違う (%d バイト, %v)", len(got), err)
	}
	res.Stored.Discard()
	if n := tempFiles(t, dir); n != 0 {
		t.Errorf("一時ファイルが %d 個残った", n)
	}
}

// 終了すると、受信中のものは取り消し、受け取り済みの一時ファイルも消す。
func TestHTTP_ShutdownRemovesTempFiles(t *testing.T) {
	url := httpServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, 2<<20))
		if r.URL.Path == "/endless" {
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		}
	})
	dir := t.TempDir()
	s, client := newHTTP(t, dir)
	send := func(path string) error {
		_, err := s.Send(context.Background(), httpdomain.Request{
			Method: http.MethodGet, URL: url + path, Settings: httpdomain.Settings{MaxResponseMB: 1},
		})
		return err
	}
	if err := send("/"); err != nil {
		t.Fatal(err)
	}
	receiving := make(chan error, 1)
	go func() { receiving <- send("/endless") }()
	for end := time.Now().Add(5 * time.Second); tempFiles(t, dir) < 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("受信が始まらない")
		}
	}
	if !s.Shutdown(5 * time.Second) {
		t.Fatal("送信が終わらない")
	}
	if err := <-receiving; !errors.Is(err, context.Canceled) {
		t.Errorf("%v, want context.Canceled", err)
	}
	client.Close()
	if n := tempFiles(t, dir); n != 0 {
		t.Errorf("一時ファイルが %d 個残った", n)
	}
}

// 後始末せずに終わったときの一時ファイルは、次の起動で消す。
func TestHTTP_NextStartRemovesLeftovers(t *testing.T) {
	url := httpServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 2<<20)) })
	dir := t.TempDir()
	s, _ := newHTTP(t, dir)
	if _, err := s.Send(t.Context(), httpdomain.Request{Method: http.MethodGet, URL: url, Settings: httpdomain.Settings{MaxResponseMB: 1}}); err != nil {
		t.Fatal(err)
	}
	if n := tempFiles(t, dir); n != 1 {
		t.Fatalf("一時ファイルが %d 個", n)
	}
	_, next := newHTTP(t, dir)
	if err := next.RemoveLeftovers(); err != nil {
		t.Fatal(err)
	}
	if n := tempFiles(t, dir); n != 0 {
		t.Errorf("一時ファイルが %d 個残った", n)
	}
}
