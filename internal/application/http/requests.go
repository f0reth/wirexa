// Package httpapp は HTTP のアプリケーションサービスを提供する。
package httpapp

import (
	"context"
	"errors"
	"net/url"
	"os"
	"sync"
	"time"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// Requests はリクエストを送り、レスポンスを保存する。
type Requests struct {
	transport domain.Transport
	logger    cmn.Logger
	// root は送信中のすべての context の親。Shutdown で取り消す。
	root   context.Context
	stop   context.CancelFunc
	wg     sync.WaitGroup
	mu     sync.Mutex
	closed bool
}

// NewRequests は Requests を生成する。
func NewRequests(transport domain.Transport, logger cmn.Logger) *Requests {
	root, stop := context.WithCancel(context.Background())
	return &Requests{transport: transport, logger: logger, root: root, stop: stop}
}

// begin は Shutdown が終わりを待つ処理を始める。成功したら、終わりに s.wg.Done を呼ぶ。
func (s *Requests) begin() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return cmn.ErrShuttingDown
	}
	s.wg.Add(1)
	return nil
}

// Send は送信してレスポンスを返す。4xx と 5xx もエラーにしない。ctx を取り消すと context.Canceled を返す。
func (s *Requests) Send(ctx context.Context, req domain.Request) (domain.Response, error) {
	if err := req.Validate(); err != nil {
		return domain.Response{}, err
	}
	if err := s.begin(); err != nil {
		return domain.Response{}, err
	}
	defer s.wg.Done()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.root, cancel)()

	target := withoutSecrets(req.URL)
	s.logger.Info("HTTP request sent", "source", "http", "method", req.Method, "url", target)
	res, err := s.transport.Do(ctx, req)
	if err != nil {
		s.logger.Error("HTTP request failed", "source", "http", "method", req.Method, "url", target, "error", withoutURL(err))
		return domain.Response{}, err
	}
	s.logger.Info("HTTP response received", "source", "http", "method", req.Method, "url", target,
		"status", res.StatusCode, "bytes", res.Size, "latency_ms", res.Elapsed.Milliseconds())
	return res, nil
}

// SaveBody は、受け取った本文の全文を path に保存する。
func (s *Requests) SaveBody(res *domain.Response, path string) error {
	if err := s.begin(); err != nil {
		return err
	}
	defer s.wg.Done()
	if res.Stored != nil {
		return res.Stored.SaveTo(path)
	}
	return os.WriteFile(path, res.Body, 0o600)
}

// Shutdown は送信をすべて取り消し、保存とともに終わるまで timeout を上限に待つ。終わったら true を返す。
func (s *Requests) Shutdown(timeout time.Duration) bool {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.stop()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// withoutSecrets は、ログに出してよい部分だけを返す。クエリと認証情報にはトークンが入ることがある。
func withoutSecrets(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "(invalid)"
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
}

// withoutURL は、エラーから送信先の URL を除いた原因を返す。
func withoutURL(err error) error {
	if e, ok := errors.AsType[*url.Error](err); ok {
		return e.Err
	}
	return err
}
