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
	"unicode/utf8"

	cmn "github.com/f0reth/Wirexa/internal/domain"
)

// IsBinary は、受信したバイト列を 16 進で扱うかを返す。文字として読めないものは、どのエンコーディングでも 16 進にする。
func IsBinary(data []byte, encoding PayloadEncoding) bool {
	return encoding == EncodingFixed || !utf8.Valid(data)
}

// FormatPayload は受信したバイト列を文字列にする。JSON は整形し、IsBinary なら区切りのない 16 進にする。
func FormatPayload(data []byte, encoding PayloadEncoding) string {
	if IsBinary(data, encoding) {
		return hex.EncodeToString(data)
	}
	if encoding == EncodingJSON {
		if formatted, err := jsontext.AppendFormat(nil, data, jsontext.WithIndent("  ")); err == nil {
			return string(formatted)
		}
	}
	return string(data)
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
// 送信するバイト列も、画面に出す大きさも、これから決まる。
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
	if field.VariableLength() && field.Length <= 0 {
		return nil, fieldErr(field.Name, "length must be > 0")
	}
	data, err := encodeValue(field, byteOrder)
	if err != nil {
		return nil, fieldErr(field.Name, err.Error())
	}
	if len(data) > field.Size() {
		return nil, fieldErr(field.Name, fmt.Sprintf("data (%d bytes) exceeds length %d", len(data), field.Length))
	}
	return padTo(data, field.Size()), nil
}

// encodeValue は値だけをバイト列にする。長さには合わせない。
func encodeValue(field Field, byteOrder binary.ByteOrder) ([]byte, error) {
	switch field.Type {
	case FieldTypeString:
		return encodeASCII(field.Value)
	case FieldTypeBytes:
		// 見やすく区切って書けるよう、空白と改行は読み飛ばす。
		data, err := hex.DecodeString(strings.Join(strings.Fields(field.Value), ""))
		if err != nil {
			return nil, fmt.Errorf("invalid hex: %w", err)
		}
		return data, nil
	}
	spec, ok := numericFieldSpecs[field.Type]
	if !ok {
		return nil, fmt.Errorf("unknown field type: %s", field.Type)
	}
	raw, err := parseNumber(field.Value, spec)
	if err != nil {
		return nil, fmt.Errorf("invalid %s: %w", field.Type, err)
	}
	return putUint(raw, spec.size, byteOrder), nil
}

func encodeASCII(value string) ([]byte, error) {
	for _, r := range value {
		if r > 0x7F {
			return nil, fmt.Errorf("character '%c' is not single-byte (ASCII only)", r)
		}
	}
	return []byte(value), nil
}

// parseNumber は 10 進の数値を読み、spec の幅のビット列にする。
func parseNumber(value string, spec numericSpec) (uint64, error) {
	bits := spec.size * 8
	switch spec.kind {
	case kindUint:
		return strconv.ParseUint(value, 10, bits)
	case kindInt:
		v, err := strconv.ParseInt(value, 10, bits)
		// 負値は 2 の補数として下位ビットに残り、putUint の切り詰めで型幅に収まる。
		return uint64(v), err //nolint:gosec // ビットパターンの再解釈が目的であり値の大小は意味を持たない
	default:
		// ParseFloat は 16 進の表記、桁区切り、Inf、NaN も受け付けるので、先に除く。
		if strings.Trim(value, "0123456789+-.eE") != "" {
			return 0, &strconv.NumError{Func: "ParseFloat", Num: value, Err: strconv.ErrSyntax}
		}
		v, err := strconv.ParseFloat(value, bits)
		if err != nil {
			return 0, err
		}
		if spec.size == 4 {
			return uint64(math.Float32bits(float32(v))), nil
		}
		return math.Float64bits(v), nil
	}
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
