// Package httpinfra は net/http でリクエストを送る。
package httpinfra

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// maxTransports は使い回す Transport の上限。プロキシの URL ごとに増えるので、達したら作り直す。
const maxTransports = 16

var (
	_ domain.Transport  = (*Client)(nil)
	_ domain.StoredBody = (*storedBody)(nil)
)

// transportKey は Transport の動きを決める設定。
type transportKey struct {
	proxyMode domain.ProxyMode
	proxyURL  string
	insecure  bool
}

// Client は domain.Transport の実装。
type Client struct {
	bodies     *bodyStore
	transports map[transportKey]*http.Transport
	// open は送るファイルを開く。テストで差し替える。
	open func(path string) (fileSource, error)
	mu   sync.Mutex
}

// NewClient は Client を生成する。大きなレスポンスは dir に一時ファイルとして置く。dir は他と共有しないこと。
func NewClient(dir string) *Client {
	return &Client{
		bodies:     newBodyStore(dir),
		transports: make(map[transportKey]*http.Transport),
		open:       func(path string) (fileSource, error) { return openFile(path) },
	}
}

// RemoveLeftovers は、前回の終了で消せなかった一時ファイルを消す。起動時に、送信を始める前に呼ぶ。
func (c *Client) RemoveLeftovers() error { return c.bodies.removeLeftovers() }

// Close は一時ファイルを消し、つないだままの接続を閉じる。送信が終わってから呼ぶ。
func (c *Client) Close() {
	c.bodies.close()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeTransports()
}

// closeTransports は c.mu を持って呼ぶ。
func (c *Client) closeTransports() {
	for _, t := range c.transports {
		t.CloseIdleConnections()
	}
	clear(c.transports)
}

// Do は req を送る。
func (c *Client) Do(ctx context.Context, req domain.Request) (domain.Response, error) {
	timeout := req.Settings.Timeout()
	ctx, cancel := context.WithTimeoutCause(ctx, timeout, fmt.Errorf("request timed out after %s", timeout))
	defer cancel()
	res, err := c.do(ctx, &req)
	if err != nil && ctx.Err() != nil {
		return domain.Response{}, context.Cause(ctx) // 取り消しと時間切れは、どこで起きても同じエラーにする。
	}
	return res, err
}

func (c *Client) do(ctx context.Context, req *domain.Request) (domain.Response, error) {
	transport, err := c.transport(&req.Settings)
	if err != nil {
		return domain.Response{}, err
	}
	body, contentType, err := c.buildBody(&req.Body)
	if err != nil {
		return domain.Response{}, err
	}
	defer body.release()
	httpReq, err := newRequest(ctx, req, body, contentType)
	if err != nil {
		return domain.Response{}, err
	}

	client := &http.Client{Transport: transport}
	if req.Settings.DisableRedirects {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	start := time.Now()
	resp, err := client.Do(httpReq)
	if err != nil {
		if fileErr := body.fileError(); fileErr != nil {
			return domain.Response{}, fileErr
		}
		return domain.Response{}, err
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // 読み終えている
	res := domain.Response{Header: resp.Header, Status: resp.Status, StatusCode: resp.StatusCode, Elapsed: time.Since(start)}
	if err := c.readBody(&res, resp.Body, req.Settings.MaxResponseBytes()); err != nil {
		return domain.Response{}, err
	}
	return res, nil
}

// readBody は r を limit まで res.Body に読む。それより長ければ、全文を一時ファイルに置く。
func (c *Client) readBody(res *domain.Response, r io.Reader, limit int64) error {
	limit = min(limit, c.bodies.limit)
	head, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return fmt.Errorf("failed to read the response: %w", err)
	}
	res.Body, res.Size = head, int64(len(head))
	if res.Size <= limit {
		return nil
	}
	stored, capped, err := c.bodies.store(io.MultiReader(bytes.NewReader(head), r))
	if err != nil {
		return err
	}
	res.Body, res.Size, res.Stored, res.Capped = head[:limit:limit], stored.size, stored, capped
	return nil
}

func newRequest(ctx context.Context, req *domain.Request, body *requestBody, contentType string) (*http.Request, error) {
	u, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	// URL に書かれたクエリは書き換えず、後ろに足す。
	if params := domain.EncodePairs(req.Params); params != "" {
		if u.RawQuery != "" {
			u.RawQuery += "&"
		}
		u.RawQuery += params
	}
	r, err := http.NewRequestWithContext(ctx, req.Method, u.String(), http.NoBody)
	if err != nil {
		return nil, err
	}
	setHeaders(r, req, contentType)
	if body.length > 0 {
		if r.Body, err = body.reader(); err != nil {
			return nil, err
		}
		// 長さが分からないと chunked になり、受け付けないサーバーがある。GetBody がないと 307 と 308 を追わない。
		r.ContentLength, r.GetBody = body.length, body.getBody
	}
	return r, nil
}

func setHeaders(r *http.Request, req *domain.Request, contentType string) {
	for _, h := range req.Headers {
		if !h.Enabled || h.Key == "" {
			continue
		}
		if strings.EqualFold(h.Key, "Host") {
			r.Host = h.Value // net/http は Header の Host を無視する。
			continue
		}
		r.Header.Add(h.Key, h.Value) // 同じ名前の行をすべて送る。
	}
	switch req.Auth.Type {
	case domain.AuthNone:
	case domain.AuthBasic:
		r.SetBasicAuth(req.Auth.Username, req.Auth.Password)
	case domain.AuthBearer:
		r.Header.Set("Authorization", "Bearer "+req.Auth.Token)
	}
	// form-data は boundary がないと読めないので、入力された Content-Type より優先する。
	if contentType != "" && (req.Body.Type == domain.BodyForm || r.Header.Get("Content-Type") == "") {
		r.Header.Set("Content-Type", contentType)
	}
}

// transport は設定に合う Transport を返す。接続を使い回せるよう、同じ設定には同じものを返す。
func (c *Client) transport(s *domain.Settings) (*http.Transport, error) {
	key := transportKey{proxyMode: s.ProxyMode, insecure: s.InsecureSkipVerify}
	if s.ProxyMode == domain.ProxyCustom {
		key.proxyURL = s.ProxyURL
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if t, ok := c.transports[key]; ok {
		return t, nil
	}
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("the default HTTP transport was replaced")
	}
	t := base.Clone()
	switch s.ProxyMode {
	case domain.ProxyNone:
		t.Proxy = nil
	case domain.ProxySystem:
		t.Proxy = http.ProxyFromEnvironment
	case domain.ProxyCustom:
		u, err := s.CustomProxy()
		if err != nil {
			return nil, err
		}
		t.Proxy = http.ProxyURL(u)
	}
	if s.InsecureSkipVerify {
		t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // G402: 利用者が選んだときだけ
	}
	if len(c.transports) >= maxTransports {
		c.closeTransports()
	}
	c.transports[key] = t
	return t, nil
}
