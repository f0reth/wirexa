package udpdomain

import (
	"time"

	cmn "github.com/f0reth/Wirexa/internal/domain"
)

// PayloadEncoding はペイロードのエンコーディング形式を表す。
type PayloadEncoding string

// エンコーディング種別定数。
const (
	EncodingText  PayloadEncoding = "text"
	EncodingJSON  PayloadEncoding = "json"
	EncodingFixed PayloadEncoding = "fixed"
)

// Validate は e が既知のエンコーディングかを検証する。
func (e PayloadEncoding) Validate() error {
	switch e {
	case EncodingText, EncodingJSON, EncodingFixed:
		return nil
	}
	return &cmn.ValidationError{Field: "encoding", Message: "unknown: " + string(e)}
}

// FieldType は固定長フィールドのデータ型を表す。
type FieldType string

// FieldType 定数。
const (
	FieldTypeString  FieldType = "string"
	FieldTypeBytes   FieldType = "bytes"
	FieldTypeUint8   FieldType = "uint8"
	FieldTypeUint16  FieldType = "uint16"
	FieldTypeUint32  FieldType = "uint32"
	FieldTypeUint64  FieldType = "uint64"
	FieldTypeInt8    FieldType = "int8"
	FieldTypeInt16   FieldType = "int16"
	FieldTypeInt32   FieldType = "int32"
	FieldTypeInt64   FieldType = "int64"
	FieldTypeFloat32 FieldType = "float32"
	FieldTypeFloat64 FieldType = "float64"
)

// FieldTypeByteSize は数値型の固定バイトサイズを返す。可変長型（string, bytes）は -1 を返す。
// サイズの定義元は encoding.go の numericFieldSpecs で、エンコード処理と同じテーブルを読む。
func FieldTypeByteSize(t FieldType) int {
	if spec, ok := numericFieldSpecs[t]; ok {
		return spec.size
	}
	return -1
}

// Endianness はバイトオーダーを表す。
type Endianness string

// Endianness 定数。
const (
	EndiannessBig    Endianness = "big"
	EndiannessLittle Endianness = "little"
)

// Field は固定長ペイロードの 1 項目。Length は可変長型（string, bytes）だけが使う。
type Field struct {
	Name   string
	Type   FieldType
	Value  string
	Length int
}

// SendRequest は送信する内容を表す。
// EncodingFixed では Fields と Endianness を、それ以外では Payload を使う。
type SendRequest struct {
	Host       string
	Encoding   PayloadEncoding
	Payload    string
	Endianness Endianness
	Fields     []Field
	Port       int
}

// Data は送信するバイト列を作る。
func (r *SendRequest) Data() ([]byte, error) {
	if err := validateAddress(r.Host, r.Port); err != nil {
		return nil, err
	}
	if r.Encoding == EncodingFixed {
		return encodeFields(r.Fields, r.Endianness)
	}
	return encodeText(r.Payload, r.Encoding)
}

// Target は名前を付けて保存した送信先を表す。
type Target struct {
	ID   string
	Name string
	Host string
	Port int
}

// Validate は送信先として使えるかを検証する。
func (t *Target) Validate() error { return validateAddress(t.Host, t.Port) }

func validateAddress(host string, port int) error {
	if host == "" {
		return &cmn.ValidationError{Field: "host", Message: "is required"}
	}
	return ValidatePort(port)
}

// ValidatePort は port が使える範囲にあるかを検証する。
func ValidatePort(port int) error {
	if port < 1 || port > 65535 {
		return &cmn.ValidationError{Field: "port", Message: "must be 1-65535"}
	}
	return nil
}

// Message は受信したパケットを表す。
type Message struct {
	Time       time.Time
	RemoteAddr string
	// Encoding は Data の表示のしかた。待ち受けを始めたときに選んだもの。
	Encoding PayloadEncoding
	Data     []byte
}
