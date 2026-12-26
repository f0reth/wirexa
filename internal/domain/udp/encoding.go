// Package udpdomain は UDP クライアントのドメイン層を提供する。
package udpdomain

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"math"
	"strconv"
	"strings"

	cmn "github.com/f0reth/Wirexa/internal/domain"
)

// FormatPayload は受信したバイト列を、エンコーディングに従って表示用の文字列にする。
func FormatPayload(data []byte, encoding PayloadEncoding) string {
	switch encoding {
	case EncodingFixed:
		return hex.EncodeToString(data)
	case EncodingJSON:
		formatted, err := jsontext.AppendFormat(nil, data, jsontext.WithIndent("  "))
		if err != nil {
			return string(data)
		}
		return string(formatted)
	default:
		return string(data)
	}
}

// encodeText は text か json の入力をバイト列にする。
func encodeText(payload string, encoding PayloadEncoding) ([]byte, error) {
	switch encoding {
	case EncodingText:
		return []byte(payload), nil
	case EncodingJSON:
		if !json.Valid([]byte(payload)) {
			return nil, &cmn.ValidationError{Field: "payload", Message: "invalid JSON"}
		}
		return []byte(payload), nil
	default:
		return nil, &cmn.ValidationError{Field: "encoding", Message: "unknown: " + string(encoding)}
	}
}

// encodeFields は固定長の項目を順につないだバイト列を作る。
func encodeFields(fields []Field, endianness Endianness) ([]byte, error) {
	if len(fields) == 0 {
		return nil, &cmn.ValidationError{Field: "fields", Message: "no fields"}
	}

	var byteOrder binary.ByteOrder = binary.LittleEndian
	if endianness == EndiannessBig {
		byteOrder = binary.BigEndian
	}

	var result []byte
	for _, field := range fields {
		data, err := encodeField(field, byteOrder)
		if err != nil {
			return nil, err
		}
		result = append(result, data...)
	}
	return result, nil
}

// numericKind は数値型フィールドの符号種別を表す。parse の呼び分けに使う。
type numericKind int

const (
	kindUint numericKind = iota
	kindInt
	kindFloat
)

// numericSpec は数値型フィールドのバイトサイズと符号種別を保持する。
type numericSpec struct {
	size int
	kind numericKind
}

// numericFieldSpecs は数値型フィールドのバイトサイズと符号種別を定義する唯一のテーブル。
// encodeNumericField と FieldTypeByteSize の双方がこれを読む。
var numericFieldSpecs = map[FieldType]numericSpec{
	FieldTypeUint8:   {size: 1, kind: kindUint},
	FieldTypeUint16:  {size: 2, kind: kindUint},
	FieldTypeUint32:  {size: 4, kind: kindUint},
	FieldTypeUint64:  {size: 8, kind: kindUint},
	FieldTypeInt8:    {size: 1, kind: kindInt},
	FieldTypeInt16:   {size: 2, kind: kindInt},
	FieldTypeInt32:   {size: 4, kind: kindInt},
	FieldTypeInt64:   {size: 8, kind: kindInt},
	FieldTypeFloat32: {size: 4, kind: kindFloat},
	FieldTypeFloat64: {size: 8, kind: kindFloat},
}

// encodeField は 1 つの項目を、型と長さに従ってバイト列にする。
func encodeField(field Field, byteOrder binary.ByteOrder) ([]byte, error) {
	switch field.Type {
	case FieldTypeString:
		return encodeVariableField(field, decodeASCII)
	case FieldTypeBytes:
		return encodeVariableField(field, decodeHex)
	}
	if spec, ok := numericFieldSpecs[field.Type]; ok {
		return encodeNumericField(field, spec, byteOrder)
	}
	return nil, fieldErr(field.Name, "unknown field type: "+string(field.Type))
}

// encodeNumericField は数値型フィールドを spec.size バイトのバイト列に変換する。
// field.Length は数値型では参照しない (サイズは型が決める)。
func encodeNumericField(field Field, spec numericSpec, byteOrder binary.ByteOrder) ([]byte, error) {
	bits := spec.size * 8
	var raw uint64
	switch spec.kind {
	case kindUint:
		v, err := strconv.ParseUint(field.Value, 10, bits)
		if err != nil {
			return nil, invalidValueErr(field, err)
		}
		raw = v
	case kindInt:
		v, err := strconv.ParseInt(field.Value, 10, bits)
		if err != nil {
			return nil, invalidValueErr(field, err)
		}
		// 負値は 2 の補数として下位ビットに残り、putUint の切り詰めで型幅に収まる。
		raw = uint64(v) //nolint:gosec // ビットパターンの再解釈が目的であり値の大小は意味を持たない
	case kindFloat:
		v, err := strconv.ParseFloat(field.Value, bits)
		if err != nil {
			return nil, invalidValueErr(field, err)
		}
		if spec.size == 4 {
			raw = uint64(math.Float32bits(float32(v)))
		} else {
			raw = math.Float64bits(v)
		}
	}
	return putUint(raw, spec.size, byteOrder), nil
}

// invalidValueErr は parse 失敗を "field 'x': invalid uint16: ..." 形式のエラーにする。
// 型名は FieldType の文字列値をそのまま使う。
func invalidValueErr(field Field, err error) *cmn.ValidationError {
	return fieldErr(field.Name, "invalid "+string(field.Type)+": "+err.Error())
}

// putUint は raw の下位 size バイトを byteOrder に従って書き出す。
// size は numericFieldSpecs の値 (1/2/4/8) のみを想定する。
func putUint(raw uint64, size int, byteOrder binary.ByteOrder) []byte {
	buf := make([]byte, size)
	switch size {
	case 1:
		buf[0] = byte(raw) //nolint:gosec // bitSize=8 の parse 結果であり下位 8 ビットのみが有効
	case 2:
		byteOrder.PutUint16(buf, uint16(raw)) //nolint:gosec // bitSize=16 の parse 結果でビット幅が保証済み
	case 4:
		byteOrder.PutUint32(buf, uint32(raw)) //nolint:gosec // bitSize=32 の parse 結果でビット幅が保証済み
	case 8:
		byteOrder.PutUint64(buf, raw)
	}
	return buf
}

// encodeVariableField は可変長フィールド (string / bytes) を field.Length バイトに整える。
// 型ごとの差分は decode のみ。
func encodeVariableField(field Field, decode func(Field) ([]byte, error)) ([]byte, error) {
	if field.Length <= 0 {
		return nil, fieldErr(field.Name, "length must be > 0")
	}
	data, err := decode(field)
	if err != nil {
		return nil, err
	}
	if len(data) > field.Length {
		return nil, fieldErr(field.Name, fmt.Sprintf("data (%d bytes) exceeds length %d", len(data), field.Length))
	}
	return padTo(data, field.Length), nil
}

func decodeASCII(field Field) ([]byte, error) {
	data := make([]byte, 0, len(field.Value))
	for _, r := range field.Value {
		if r > 0x7F {
			return nil, fieldErr(field.Name, fmt.Sprintf("character '%c' is not single-byte (ASCII only)", r))
		}
		data = append(data, byte(r)) //nolint:gosec // r <= 0x7F が保証済み
	}
	return data, nil
}

func decodeHex(field Field) ([]byte, error) {
	cleaned := strings.ReplaceAll(field.Value, " ", "")
	data, err := hex.DecodeString(cleaned)
	if err != nil {
		return nil, fieldErr(field.Name, "invalid hex: "+err.Error())
	}
	return data, nil
}

// padTo は data を length バイトまで 0x00 で右パディングする。
// len(data) >= length なら data をそのまま返す。
func padTo(data []byte, length int) []byte {
	if len(data) >= length {
		return data
	}
	padded := make([]byte, length)
	copy(padded, data)
	return padded
}

func fieldErr(name, message string) *cmn.ValidationError {
	return &cmn.ValidationError{
		Field:   "fields",
		Message: fmt.Sprintf("field '%s': %s", name, message),
	}
}
