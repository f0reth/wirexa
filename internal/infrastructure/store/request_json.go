package store

import (
	"encoding/json"
	"fmt"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// 保存するリクエストの形。domain と項目がずれると、型の変換がコンパイルできなくなる。
type (
	requestJSON struct {
		Method   string       `json:"method"`
		URL      string       `json:"url"`
		Doc      string       `json:"doc"`
		Headers  []pairJSON   `json:"headers"`
		Params   []pairJSON   `json:"params"`
		Body     bodyJSON     `json:"body"`
		Auth     authJSON     `json:"auth"`
		Settings settingsJSON `json:"settings"`
	}
	pairJSON struct {
		Key     string `json:"key"`
		Value   string `json:"value"`
		Enabled bool   `json:"enabled"`
	}
	bodyJSON struct {
		Type       domain.BodyType `json:"type"`
		JSON       string          `json:"json"`
		Text       string          `json:"text"`
		URLEncoded []pairJSON      `json:"urlEncoded"`
		Form       []formRowJSON   `json:"form"`
		File       string          `json:"file"`
	}
	formRowJSON struct {
		Key         string             `json:"key"`
		Value       string             `json:"value"`
		File        string             `json:"file"`
		ContentType string             `json:"contentType"`
		Kind        domain.FormRowKind `json:"kind"`
		Enabled     bool               `json:"enabled"`
	}
	authJSON struct {
		Type     domain.AuthType `json:"type"`
		Username string          `json:"username"`
		Password string          `json:"password"`
		Token    string          `json:"token"`
	}
	settingsJSON struct {
		ProxyMode          domain.ProxyMode `json:"proxyMode"`
		ProxyURL           string           `json:"proxyUrl"`
		TimeoutSec         int              `json:"timeoutSec"`
		MaxResponseMB      int              `json:"maxResponseMb"`
		InsecureSkipVerify bool             `json:"insecureSkipVerify"`
		DisableRedirects   bool             `json:"disableRedirects"`
	}
)

func encodeRequest(r *domain.Request) (string, error) {
	data, err := json.Marshal(requestJSON{
		Method: r.Method, URL: r.URL, Doc: r.Doc,
		Headers: convert(r.Headers, toPairJSON), Params: convert(r.Params, toPairJSON),
		Body: bodyJSON{
			Type: r.Body.Type, JSON: r.Body.JSON, Text: r.Body.Text, File: r.Body.File,
			URLEncoded: convert(r.Body.URLEncoded, toPairJSON),
			Form:       convert(r.Body.Form, func(row domain.FormRow) formRowJSON { return formRowJSON(row) }),
		},
		Auth: authJSON(r.Auth), Settings: settingsJSON(r.Settings),
	})
	return string(data), err
}

func decodeRequest(text string) (domain.Request, error) {
	var r requestJSON
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		return domain.Request{}, fmt.Errorf("the saved request is not readable: %w", err)
	}
	return domain.Request{
		Method: r.Method, URL: r.URL, Doc: r.Doc,
		Headers: convert(r.Headers, fromPairJSON), Params: convert(r.Params, fromPairJSON),
		Body: domain.Body{
			Type: r.Body.Type, JSON: r.Body.JSON, Text: r.Body.Text, File: r.Body.File,
			URLEncoded: convert(r.Body.URLEncoded, fromPairJSON),
			Form:       convert(r.Body.Form, func(row formRowJSON) domain.FormRow { return domain.FormRow(row) }),
		},
		Auth: domain.Auth(r.Auth), Settings: domain.Settings(r.Settings),
	}, nil
}

func toPairJSON(p domain.Pair) pairJSON { return pairJSON(p) }

func fromPairJSON(p pairJSON) domain.Pair { return domain.Pair(p) }

func convert[A, B any](in []A, f func(A) B) []B {
	out := make([]B, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}
