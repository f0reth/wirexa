package httpdomain

import (
	"errors"
	"testing"
	"time"

	cmn "github.com/f0reth/Wirexa/internal/domain"
)

func TestRequest_Validate(t *testing.T) {
	ok := Request{Method: "GET", URL: "http://a"}
	proxy := func(url string) Request {
		r := ok
		r.Settings = Settings{ProxyMode: ProxyCustom, ProxyURL: url}
		return r
	}
	for name, tc := range map[string]struct {
		req   Request
		field string
	}{
		"ok":            {ok, ""},
		"method":        {Request{Method: "get", URL: "http://a"}, "method"},
		"empty method":  {Request{URL: "http://a"}, "method"},
		"spaces":        {Request{Method: "GET", URL: " HTTPS://a:1/b "}, ""},
		"empty URL":     {Request{Method: "GET", URL: "  "}, "URL"},
		"bare host":     {Request{Method: "GET", URL: "example.com/a"}, "URL"},
		"host and port": {Request{Method: "GET", URL: "localhost:8080/a"}, "URL"},
		"no host":       {Request{Method: "GET", URL: "http:///a"}, "URL"},
		"broken URL":    {Request{Method: "GET", URL: "http://[::1"}, "URL"},
		"other scheme":  {Request{Method: "GET", URL: "ftp://a"}, "URL"},
		"proxy":         {proxy("socks5://p:1"), ""},
		"empty proxy":   {proxy(""), "proxy URL"},
		"no scheme":     {proxy("proxy.example:8080"), "proxy URL"},
		"broken proxy":  {proxy("http://[::1"), "proxy URL"},
		"unknown proxy": {proxy("ftp://p"), "proxy URL"},
		"unused proxy":  {Request{Method: "GET", URL: "http://a", Settings: Settings{ProxyMode: ProxyNone, ProxyURL: "bad"}}, ""},
	} {
		err := tc.req.Validate()
		if tc.field == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if e, isValidation := errors.AsType[*cmn.ValidationError](err); !isValidation || e.Field != tc.field {
			t.Errorf("%s: %v, want %s のエラー", name, err, tc.field)
		}
	}
}

func TestEncodePairs(t *testing.T) {
	got := EncodePairs([]Pair{
		{"z", "1 2", true},
		{"off", "x", false},
		{"", "x", true},
		{"a&b", "日本=", true},
		{"z", "", true},
	})
	if want := "z=1+2&a%26b=%E6%97%A5%E6%9C%AC%3D&z="; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestSettings_Limits(t *testing.T) {
	for _, tc := range []struct {
		in      Settings
		timeout time.Duration
		bytes   int64
	}{
		{Settings{}, 120 * time.Second, 10 << 20},
		{Settings{TimeoutSec: -1, MaxResponseMB: -1}, 120 * time.Second, 10 << 20},
		{Settings{TimeoutSec: 5, MaxResponseMB: 1}, 5 * time.Second, 1 << 20},
		{Settings{TimeoutSec: 1 << 40, MaxResponseMB: 1 << 50}, 24 * time.Hour, 1 << 30}, // あふれない。
	} {
		if timeout, bytes := tc.in.Timeout(), tc.in.MaxResponseBytes(); timeout != tc.timeout || bytes != tc.bytes {
			t.Errorf("%+v: %v %d, want %v %d", tc.in, timeout, bytes, tc.timeout, tc.bytes)
		}
	}
}

func TestFileContentType(t *testing.T) {
	for path, want := range map[string]string{`C:\a\b.JSON`: "application/json", "a": "application/octet-stream", "a.zzz": "application/octet-stream"} {
		if got := FileContentType(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}
