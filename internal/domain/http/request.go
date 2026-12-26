// Package httpdomain は HTTP クライアントのドメイン層を提供する。
package httpdomain

import (
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	cmn "github.com/f0reth/Wirexa/internal/domain"
)

// Methods は送れるメソッド。画面の選択肢もこの順に並べる。
var Methods = []string{
	http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions,
}

// Request は送信する内容。
type Request struct {
	Method   string
	URL      string
	Doc      string
	Headers  []Pair
	Params   []Pair
	Body     Body
	Auth     Auth
	Settings Settings
}

// NewRequest は、作ったばかりのリクエストを返す。開発中のサーバーは自己署名の証明書を使うことが多いので、証明書は確かめない。
func NewRequest() Request {
	return Request{
		Method:   http.MethodGet,
		Body:     Body{Type: BodyNone},
		Auth:     Auth{Type: AuthNone},
		Settings: Settings{ProxyMode: ProxyNone, InsecureSkipVerify: true},
	}
}

// Validate は、送る前に分かる誤りを返す。
func (r *Request) Validate() error {
	if !slices.Contains(Methods, r.Method) {
		return &cmn.ValidationError{Field: "method", Message: r.Method}
	}
	if u, err := url.Parse(strings.TrimSpace(r.URL)); err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return &cmn.ValidationError{Field: "URL", Message: "use a form such as https://example.com/path"}
	}
	if r.Settings.ProxyMode == ProxyCustom {
		if _, err := r.Settings.CustomProxy(); err != nil {
			return err
		}
	}
	return nil
}

// Pair はヘッダーやパラメーターの 1 行。
type Pair struct {
	Key     string
	Value   string
	Enabled bool
}

// EncodePairs は有効な行を application/x-www-form-urlencoded の文字列にする。
// url.Values はキーの順に並べ替えるので使わず、画面の行の順を保つ。
func EncodePairs(pairs []Pair) string {
	var sb strings.Builder
	for _, p := range pairs {
		if !p.Enabled || p.Key == "" {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteByte('&')
		}
		sb.WriteString(url.QueryEscape(p.Key) + "=" + url.QueryEscape(p.Value))
	}
	return sb.String()
}

// BodyType は本文の種類。
type BodyType string

// 本文の種類。
const (
	BodyNone       BodyType = "none"
	BodyJSON       BodyType = "json"
	BodyText       BodyType = "text"
	BodyURLEncoded BodyType = "form-urlencoded"
	BodyForm       BodyType = "form-data"
	BodyFile       BodyType = "file"
)

// Body は本文。種類を切り替えても入力が消えないよう、種類ごとの内容を別々に持つ。送るのは Type のものだけ。
type Body struct {
	Type       BodyType
	JSON       string
	Text       string
	URLEncoded []Pair
	Form       []FormRow
	// File は送るファイルのパス。空なら未選択。
	File string
}

// FormRowKind は form-data の行の値の種類。
type FormRowKind string

// form-data の行の値の種類。
const (
	FormText FormRowKind = "text"
	FormJSON FormRowKind = "json"
	FormFile FormRowKind = "file"
)

// FormRow は form-data の 1 行。Value と File を分けて持ち、種類を切り替えても互いの入力を消さない。
type FormRow struct {
	Key   string
	Value string
	// File は Kind が FormFile のときに送るファイルのパス。空なら未選択。
	File string
	// ContentType が空なら Kind から決める。
	ContentType string
	Kind        FormRowKind
	Enabled     bool
}

// FileContentType は拡張子から Content-Type を決める。
func FileContentType(path string) string {
	if ct := mime.TypeByExtension(filepath.Ext(path)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

// AuthType は認証の種類。
type AuthType string

// 認証の種類。
const (
	AuthNone   AuthType = "none"
	AuthBasic  AuthType = "basic"
	AuthBearer AuthType = "bearer"
)

// Auth は認証情報。
type Auth struct {
	Type     AuthType
	Username string
	Password string
	Token    string
}

// ProxyMode はプロキシの使い方。
type ProxyMode string

// プロキシの使い方。
const (
	ProxyNone   ProxyMode = "none"
	ProxySystem ProxyMode = "system"
	ProxyCustom ProxyMode = "custom"
)

// 設定が 0 以下のときに使う値と、設定できる上限。
const (
	DefaultTimeoutSec    = 120
	DefaultMaxResponseMB = 10
	maxTimeoutSec        = 24 * 60 * 60
	// MaxResponseMB は 1 つのレスポンスを受け取る上限。これを超えた分は、どこにも残さない。
	MaxResponseMB = 1024
)

// Settings はリクエストごとの送り方。
type Settings struct {
	ProxyMode ProxyMode
	ProxyURL  string
	// TimeoutSec は、本文を受け取り終えるまでの秒数。
	TimeoutSec int
	// MaxResponseMB は、画面に出すために読み込む本文の大きさ。
	MaxResponseMB      int
	InsecureSkipVerify bool
	DisableRedirects   bool
}

// Timeout は待つ時間を返す。
func (s *Settings) Timeout() time.Duration {
	return time.Duration(orDefault(s.TimeoutSec, DefaultTimeoutSec, maxTimeoutSec)) * time.Second
}

// MaxResponseBytes は、画面に出すために読み込む本文のバイト数を返す。
func (s *Settings) MaxResponseBytes() int64 {
	return int64(orDefault(s.MaxResponseMB, DefaultMaxResponseMB, MaxResponseMB)) << 20
}

func orDefault(v, def, limit int) int {
	if v <= 0 {
		return def
	}
	return min(v, limit)
}

// CustomProxy は入力されたプロキシを返す。使えないものを黙って直結にすると、通したつもりの通信がそのまま出てしまう。
func (s *Settings) CustomProxy() (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(s.ProxyURL))
	if err != nil || u.Hostname() == "" || !slices.Contains([]string{"http", "https", "socks5", "socks5h"}, u.Scheme) {
		return nil, &cmn.ValidationError{Field: "proxy URL", Message: "use a form such as http://proxy.example:8080"}
	}
	return u, nil
}
