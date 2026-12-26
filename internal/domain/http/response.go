package httpdomain

import "time"

// Response は受け取ったレスポンス。
type Response struct {
	// Header は、同じ名前のヘッダーの値をすべて持つ。
	Header map[string][]string
	// Stored は、本文が設定の上限を超えたときの全文。nil なら Body が全文。使い終えたら Discard を呼ぶ。
	Stored StoredBody
	Status string
	Body   []byte
	// Size は受け取ったバイト数。Capped なら、レスポンスの全長より小さい。
	Size       int64
	Elapsed    time.Duration
	StatusCode int
	// Capped は、受け取る上限に達して残りを捨てたことを示す。このとき Stored も全文ではない。
	Capped bool
}

// ContentType は Content-Type ヘッダーを返す。
func (r *Response) ContentType() string {
	if v := r.Header["Content-Type"]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// StoredBody は一時ファイルに置いた本文。
type StoredBody interface {
	// SaveTo は dst に写す。何度でも呼べる。
	SaveTo(dst string) error
	// Discard は一時ファイルを消す。待たずに戻り、保存の途中なら終わってから消す。
	Discard()
}
