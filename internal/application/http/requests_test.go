package httpapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

type transportFunc func(ctx context.Context, req domain.Request) (domain.Response, error)

func (f transportFunc) Do(ctx context.Context, req domain.Request) (domain.Response, error) {
	return f(ctx, req)
}

// recorder はログをつないだ文字列にする。
type recorder struct {
	strings.Builder
	mu sync.Mutex
}

func (r *recorder) add(msg string, args []any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fmt.Fprintln(r, append([]any{msg}, args...)...)
}

func (r *recorder) Info(msg string, args ...any)  { r.add(msg, args) }
func (r *recorder) Debug(msg string, args ...any) { r.add(msg, args) }
func (r *recorder) Error(msg string, args ...any) { r.add(msg, args) }

var request = domain.Request{Method: "GET", URL: "http://user:pw@host/path?token=secret#frag"}

func TestSend(t *testing.T) {
	log := &recorder{}
	fail := error(nil)
	calls := 0
	s := NewRequests(transportFunc(func(_ context.Context, req domain.Request) (domain.Response, error) {
		calls++
		if req.URL != request.URL {
			t.Errorf("URL = %q", req.URL)
		}
		return domain.Response{StatusCode: http.StatusServiceUnavailable}, fail
	}), log)

	if res, err := s.Send(t.Context(), request); err != nil || res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("%+v, %v: 5xx はエラーにしない", res, err)
	}
	refused := errors.New("refused")
	fail = &url.Error{Op: "Get", URL: request.URL, Err: refused}
	if _, err := s.Send(t.Context(), request); !errors.Is(err, refused) {
		t.Errorf("%v, want refused", err)
	}
	if _, err := s.Send(t.Context(), domain.Request{Method: "TRACE", URL: "http://a"}); err == nil || calls != 2 {
		t.Errorf("使えないメソッドを送った (%d 回, %v)", calls, err)
	}
	if out := log.String(); strings.Contains(out, "secret") || strings.Contains(out, "pw") || !strings.Contains(out, "http://host/path") || !strings.Contains(out, "refused") {
		t.Errorf("ログ:\n%s", out)
	}
}

// blocked は取り消されるまで戻らない Transport。
func blocked(ctx context.Context, _ domain.Request) (domain.Response, error) {
	<-ctx.Done()
	return domain.Response{}, ctx.Err()
}

func TestSend_CancelOnlyOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewRequests(transportFunc(blocked), &recorder{})
		send := func(ctx context.Context) chan error {
			done := make(chan error, 1)
			go func() {
				_, err := s.Send(ctx, request)
				done <- err
			}()
			return done
		}
		ctx, cancel := context.WithCancel(t.Context())
		first, second := send(ctx), send(t.Context())
		synctest.Wait()
		cancel()
		if err := <-first; !errors.Is(err, context.Canceled) {
			t.Errorf("取り消した送信: %v", err)
		}
		synctest.Wait()
		select {
		case err := <-second:
			t.Fatalf("別の送信まで終わった: %v", err)
		default:
		}
		if !s.Shutdown(time.Second) {
			t.Error("終了を待ちきれない")
		}
		if err := <-second; !errors.Is(err, context.Canceled) {
			t.Errorf("終了で取り消した送信: %v", err)
		}
		if _, err := s.Send(t.Context(), request); !errors.Is(err, cmn.ErrShuttingDown) {
			t.Errorf("終了後の送信: %v", err)
		}
		if err := s.SaveBody(&domain.Response{}, "x"); !errors.Is(err, cmn.ErrShuttingDown) {
			t.Errorf("終了後の保存: %v", err)
		}
	})
}

// slowBody は保存に d かかる本文。
type slowBody struct {
	d    time.Duration
	path string
}

func (b *slowBody) SaveTo(path string) error {
	b.path = path
	time.Sleep(b.d)
	return nil
}
func (*slowBody) Discard() {}

// 保存の途中で終了すると、終わるまで待つ。上限を過ぎたらあきらめる。
func TestShutdown_WaitsForSave(t *testing.T) {
	for d, want := range map[time.Duration]bool{time.Second: true, time.Minute: false} {
		synctest.Test(t, func(t *testing.T) {
			s := NewRequests(transportFunc(blocked), &recorder{})
			body := &slowBody{d: d}
			go func() { _ = s.SaveBody(&domain.Response{Body: []byte("head"), Stored: body}, "all.bin") }()
			synctest.Wait()
			if got := s.Shutdown(3 * time.Second); got != want || body.path != "all.bin" {
				t.Errorf("保存に %v: Shutdown = %v (%q), want %v", d, got, body.path, want)
			}
			time.Sleep(d) // 保存の goroutine を終わらせる。
		})
	}
}

func TestSaveBody_InMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "body.bin")
	s := NewRequests(transportFunc(blocked), &recorder{})
	if err := s.SaveBody(&domain.Response{Body: []byte{0, 255}}, path); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "\x00\xff" {
		t.Errorf("%q, %v", got, err)
	}
}
