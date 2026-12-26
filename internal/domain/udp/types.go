package udpdomain

import (
	"encoding/binary"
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

// FieldTypes は選べる型を、画面に並べる順に持つ。
var FieldTypes = []FieldType{
	FieldTypeString, FieldTypeBytes,
	FieldTypeUint8, FieldTypeUint16, FieldTypeUint32, FieldTypeUint64,
	FieldTypeInt8, FieldTypeInt16, FieldTypeInt32, FieldTypeInt64,
	FieldTypeFloat32, FieldTypeFloat64,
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

// VariableLength は、大きさを Length で決める型かを返す。
func (f *Field) VariableLength() bool {
	return f.Type == FieldTypeString || f.Type == FieldTypeBytes
}

// Size は送信するときのバイト数を返す。
func (f *Field) Size() int {
	if f.VariableLength() {
		return f.Length
	}
	return numericFieldSpecs[f.Type].size
}

// ValueSize は入力した値のバイト数を返す。型に合わない値ならエラーを返す。
// 送信と同じ変換をするので、入力中の判定と送信の結果は食い違わない。
func (f *Field) ValueSize() (int, error) {
	data, err := encodeValue(*f, binary.BigEndian)
	return len(data), err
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
