package udpdomain

import (
	"bytes"
	"errors"
	"testing"

	cmn "github.com/f0reth/Wirexa/internal/domain"
)

func TestEncodeFields_SingleField(t *testing.T) {
	tests := []struct {
		name    string
		payload []Field
		want    []byte
		wantErr bool
	}{
		{
			name: "single field with exact length",
			payload: []Field{
				{Name: "field1", Type: FieldTypeString, Length: 5, Value: "hello"},
			},
			want:    []byte{'h', 'e', 'l', 'l', 'o'},
			wantErr: false,
		},
		{
			name: "single field with padding",
			payload: []Field{
				{Name: "field1", Type: FieldTypeString, Length: 4, Value: "hi"},
			},
			want:    []byte{'h', 'i', 0x00, 0x00},
			wantErr: false,
		},
		{
			name: "single field exceeds length",
			payload: []Field{
				{Name: "field1", Type: FieldTypeString, Length: 2, Value: "hello"},
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "empty field value",
			payload: []Field{
				{Name: "field1", Type: FieldTypeString, Length: 2, Value: ""},
			},
			want:    []byte{0x00, 0x00},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := encodeFields(tt.payload, EndiannessBig)
			if (err != nil) != tt.wantErr {
				t.Errorf("encodeFields() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && !bytes.Equal(got, tt.want) {
				t.Errorf("encodeFields() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEncodeFields_MultipleFields(t *testing.T) {
	tests := []struct {
		name    string
		payload []Field
		want    []byte
		wantErr bool
	}{
		{
			name: "multiple fields exact lengths",
			payload: []Field{
				{Name: "header", Type: FieldTypeString, Length: 3, Value: "HDR"},
				{Name: "payload", Type: FieldTypeString, Length: 4, Value: "DATA"},
			},
			want:    []byte{'H', 'D', 'R', 'D', 'A', 'T', 'A'},
			wantErr: false,
		},
		{
			name: "multiple fields with padding",
			payload: []Field{
				{Name: "field1", Type: FieldTypeString, Length: 4, Value: "AB"},
				{Name: "field2", Type: FieldTypeString, Length: 2, Value: "C"},
			},
			want:    []byte{'A', 'B', 0x00, 0x00, 'C', 0x00},
			wantErr: false,
		},
		{
			name: "three fields",
			payload: []Field{
				{Name: "f1", Type: FieldTypeString, Length: 1, Value: "X"},
				{Name: "f2", Type: FieldTypeString, Length: 1, Value: "Y"},
				{Name: "f3", Type: FieldTypeString, Length: 1, Value: "Z"},
			},
			want:    []byte{'X', 'Y', 'Z'},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := encodeFields(tt.payload, EndiannessBig)
			if (err != nil) != tt.wantErr {
				t.Errorf("encodeFields() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && !bytes.Equal(got, tt.want) {
				t.Errorf("encodeFields() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEncodeFields_ErrorCases(t *testing.T) {
	tests := []struct {
		payload []Field
		name    string
		wantErr bool
	}{
		{
			name:    "nil payload",
			payload: nil,
			wantErr: true,
		},
		{
			name:    "empty fields",
			payload: []Field{},
			wantErr: true,
		},
		{
			name: "invalid length (<=0)",
			payload: []Field{
				{Name: "field1", Type: FieldTypeString, Length: 0, Value: "hello"},
			},
			wantErr: true,
		},
		{
			name: "non-ASCII multibyte character",
			payload: []Field{
				{Name: "field1", Type: FieldTypeString, Length: 4, Value: "あ"},
			},
			wantErr: true,
		},
		{
			name: "value exceeds field length",
			payload: []Field{
				{Name: "field1", Type: FieldTypeString, Length: 2, Value: "hello"},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := encodeFields(tt.payload, EndiannessBig)
			if (err != nil) != tt.wantErr {
				t.Errorf("encodeFields() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestEncodeFields_NumericTypes(t *testing.T) {
	tests := []struct {
		name       string
		field      Field
		endianness Endianness
		want       []byte
		wantErr    bool
	}{
		{
			name:       "uint8",
			field:      Field{Name: "f", Type: FieldTypeUint8, Value: "255"},
			endianness: EndiannessBig,
			want:       []byte{0xFF},
		},
		{
			name:       "uint16 big-endian",
			field:      Field{Name: "f", Type: FieldTypeUint16, Value: "256"},
			endianness: EndiannessBig,
			want:       []byte{0x01, 0x00},
		},
		{
			name:       "uint16 little-endian",
			field:      Field{Name: "f", Type: FieldTypeUint16, Value: "256"},
			endianness: EndiannessLittle,
			want:       []byte{0x00, 0x01},
		},
		{
			name:       "uint32 big-endian",
			field:      Field{Name: "f", Type: FieldTypeUint32, Value: "1"},
			endianness: EndiannessBig,
			want:       []byte{0x00, 0x00, 0x00, 0x01},
		},
		{
			name:       "int8 negative",
			field:      Field{Name: "f", Type: FieldTypeInt8, Value: "-1"},
			endianness: EndiannessBig,
			want:       []byte{0xFF},
		},
		{
			name:       "int16 big-endian negative",
			field:      Field{Name: "f", Type: FieldTypeInt16, Value: "-1"},
			endianness: EndiannessBig,
			want:       []byte{0xFF, 0xFF},
		},
		{
			name:       "bytes type",
			field:      Field{Name: "f", Type: FieldTypeBytes, Length: 3, Value: "0a1b2c"},
			endianness: EndiannessBig,
			want:       []byte{0x0A, 0x1B, 0x2C},
		},
		{
			name:       "uint8 overflow",
			field:      Field{Name: "f", Type: FieldTypeUint8, Value: "256"},
			endianness: EndiannessBig,
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := []Field{tt.field}
			got, err := encodeFields(payload, tt.endianness)
			if (err != nil) != tt.wantErr {
				t.Errorf("error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && !bytes.Equal(got, tt.want) {
				t.Errorf("got = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEncodeFields_NumericTypes_Int32_Int64_Float(t *testing.T) {
	tests := []struct {
		name       string
		endianness Endianness
		field      Field
		wantLen    int
		wantErr    bool
	}{
		{
			name:       "int32 big-endian",
			field:      Field{Name: "f", Type: FieldTypeInt32, Value: "-1"},
			endianness: EndiannessBig,
			wantLen:    4,
		},
		{
			name:       "int64 big-endian",
			field:      Field{Name: "f", Type: FieldTypeInt64, Value: "1"},
			endianness: EndiannessBig,
			wantLen:    8,
		},
		{
			name:       "float32 big-endian",
			field:      Field{Name: "f", Type: FieldTypeFloat32, Value: "1.5"},
			endianness: EndiannessBig,
			wantLen:    4,
		},
		{
			name:       "float64 big-endian",
			field:      Field{Name: "f", Type: FieldTypeFloat64, Value: "3.14"},
			endianness: EndiannessBig,
			wantLen:    8,
		},
		{
			name:       "uint64 big-endian",
			field:      Field{Name: "f", Type: FieldTypeUint64, Value: "1000"},
			endianness: EndiannessBig,
			wantLen:    8,
		},
		{
			name:       "int32 invalid",
			field:      Field{Name: "f", Type: FieldTypeInt32, Value: "not-a-number"},
			endianness: EndiannessBig,
			wantErr:    true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := []Field{tt.field}
			got, err := encodeFields(payload, tt.endianness)
			if (err != nil) != tt.wantErr {
				t.Errorf("error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && len(got) != tt.wantLen {
				t.Errorf("len(got) = %d, want %d", len(got), tt.wantLen)
			}
		})
	}
}

func TestEncodeFields_BytesType_InvalidHex(t *testing.T) {
	payload := []Field{
		{Name: "f", Type: FieldTypeBytes, Length: 4, Value: "ZZZZ"},
	}
	_, err := encodeFields(payload, EndiannessBig)
	if err == nil {
		t.Error("expected error for invalid hex, got nil")
	}
}

func TestEncodeFields_BytesType_ExceedsLength(t *testing.T) {
	payload := []Field{
		{Name: "f", Type: FieldTypeBytes, Length: 2, Value: "aabbccdd"},
	}
	_, err := encodeFields(payload, EndiannessBig)
	if err == nil {
		t.Error("expected error for bytes exceeding length, got nil")
	}
}

func TestEncodeFields_UnknownFieldType(t *testing.T) {
	payload := []Field{
		{Name: "f", Type: "unknown_type", Value: "123"},
	}
	_, err := encodeFields(payload, EndiannessBig)
	if err == nil {
		t.Error("expected error for unknown field type, got nil")
	}
}

// bytes 型の値は空白で区切って書ける。
func TestEncodeFields_BytesType_SpaceSeparated(t *testing.T) {
	got, err := encodeFields([]Field{{Name: "f", Type: FieldTypeBytes, Length: 3, Value: "AA BB CC"}}, EndiannessBig)
	if want := []byte{0xAA, 0xBB, 0xCC}; err != nil || !bytes.Equal(got, want) {
		t.Errorf("got %v %v, want %v", got, err, want)
	}
}

// TestEncodeField_ErrorMessages はエラー文言が UI にそのまま出るため、
// 型名と書式が崩れていないことを確認する。
func TestEncodeField_ErrorMessages(t *testing.T) {
	tests := []struct {
		name  string
		want  string
		field Field
	}{
		{
			name:  "numeric parse failure names the field type",
			field: Field{Name: "f", Type: FieldTypeUint16, Value: "abc"},
			want:  `field 'f': invalid uint16: strconv.ParseUint: parsing "abc": invalid syntax`,
		},
		{
			name:  "numeric overflow names the field type",
			field: Field{Name: "count", Type: FieldTypeUint8, Value: "256"},
			want:  `field 'count': invalid uint8: strconv.ParseUint: parsing "256": value out of range`,
		},
		{
			name:  "float parse failure names the field type",
			field: Field{Name: "ratio", Type: FieldTypeFloat32, Value: "x"},
			want:  `field 'ratio': invalid float32: strconv.ParseFloat: parsing "x": invalid syntax`,
		},
		{
			name:  "string length must be positive",
			field: Field{Name: "hdr", Type: FieldTypeString, Length: 0, Value: "a"},
			want:  `field 'hdr': length must be > 0`,
		},
		{
			name:  "string rejects non-ASCII",
			field: Field{Name: "hdr", Type: FieldTypeString, Length: 4, Value: "あ"},
			want:  `field 'hdr': character 'あ' is not single-byte (ASCII only)`,
		},
		{
			name:  "string exceeding length reports both sizes",
			field: Field{Name: "hdr", Type: FieldTypeString, Length: 2, Value: "hello"},
			want:  `field 'hdr': data (5 bytes) exceeds length 2`,
		},
		{
			name:  "bytes rejects invalid hex",
			field: Field{Name: "raw", Type: FieldTypeBytes, Length: 4, Value: "ZZ"},
			want:  `field 'raw': invalid hex: encoding/hex: invalid byte: U+005A 'Z'`,
		},
		{
			name:  "bytes exceeding length reports both sizes",
			field: Field{Name: "raw", Type: FieldTypeBytes, Length: 2, Value: "aabbcc"},
			want:  `field 'raw': data (3 bytes) exceeds length 2`,
		},
		{
			name:  "unknown field type is echoed back",
			field: Field{Name: "f", Type: "nope", Value: "1"},
			want:  `field 'f': unknown field type: nope`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := []Field{tt.field}
			_, err := encodeFields(payload, EndiannessBig)
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			var vErr *cmn.ValidationError
			if !errors.As(err, &vErr) {
				t.Fatalf("expected *cmn.ValidationError, got %T", err)
			}
			if vErr.Field != "fields" {
				t.Errorf("Field = %q, want %q", vErr.Field, "fields")
			}
			if vErr.Message != tt.want {
				t.Errorf("Message = %q, want %q", vErr.Message, tt.want)
			}
		})
	}
}

// 選べる型はすべて送信でき、Size のとおりの大きさになる。数値型は Length を無視する。
func TestEncodeFields_SizeOfEveryType(t *testing.T) {
	for _, ft := range FieldTypes {
		f := Field{Name: "f", Type: ft, Value: "11", Length: 99}
		got, err := encodeFields([]Field{f}, EndiannessBig)
		if err != nil || len(got) == 0 || len(got) != f.Size() {
			t.Errorf("%s: %d bytes %v, want %d", ft, len(got), err, f.Size())
		}
		if f.VariableLength() != (len(got) == 99) {
			t.Errorf("%s: VariableLength = %t, %d bytes", ft, f.VariableLength(), len(got))
		}
	}
}

func TestField_ValueSize(t *testing.T) {
	tests := []struct {
		fieldType FieldType
		valid     map[string]int // 値とそのバイト数
		invalid   []string
	}{
		{FieldTypeString, map[string]int{"": 0, "hello": 5, "\t\n\u007f": 3}, []string{"あ", "a\u0080", "🙂"}},
		{FieldTypeBytes, map[string]int{"": 0, "0aFF": 2, "0a 1b\t2c\n": 3}, []string{"abc", "0a 1", "zz", "0x0a"}},
		{FieldTypeUint8, map[string]int{"0": 1, "255": 1}, []string{"", " ", "256", "-1", "+5", "1.5"}},
		{FieldTypeUint16, map[string]int{"65535": 2}, []string{"65536", "-1", "0x10"}},
		{FieldTypeUint32, map[string]int{"4294967295": 4}, []string{"4294967296"}},
		{FieldTypeUint64, map[string]int{"18446744073709551615": 8}, []string{"18446744073709551616", "1_000"}},
		{FieldTypeInt8, map[string]int{"-128": 1, "127": 1}, []string{"-129", "128", "1.5"}},
		{FieldTypeInt16, map[string]int{"-32768": 2, "32767": 2}, []string{"-32769", "32768"}},
		{FieldTypeInt32, map[string]int{"-2147483648": 4, "2147483647": 4}, []string{"-2147483649", "2147483648"}},
		{FieldTypeInt64, map[string]int{"-9223372036854775808": 8, "9223372036854775807": 8}, []string{"-9223372036854775809", "9223372036854775808"}},
		{
			FieldTypeFloat32,
			map[string]int{"1": 4, "-1": 4, "+1": 4, ".5": 4, "5.": 4, "1e3": 4, "-1.5E-3": 4, "3.4028234663852886e38": 4},
			[]string{"", " 1.5 ", "abc", "3.40283e38", "-3.40283e38", "Infinity", "-inf", "NaN", "0x1p4", "0X1P4", "1_000", "1_0", ".", "e3", "1e"},
		},
		{FieldTypeFloat64, map[string]int{"1.7e308": 8, "3.5e38": 8}, []string{"1.8e308", "Infinity", "NaN", "0x1p4"}},
		{"unknown", nil, []string{"1"}},
	}
	for _, tt := range tests {
		for value, want := range tt.valid {
			f := Field{Type: tt.fieldType, Value: value}
			if got, err := f.ValueSize(); err != nil || got != want {
				t.Errorf("%s %q: %d %v, want %d", tt.fieldType, value, got, err, want)
			}
		}
		for _, value := range tt.invalid {
			f := Field{Type: tt.fieldType, Value: value}
			if _, err := f.ValueSize(); err == nil {
				t.Errorf("%s %q を受け入れた", tt.fieldType, value)
			}
		}
	}
}

func TestPadTo(t *testing.T) {
	tests := []struct {
		name   string
		data   []byte
		want   []byte
		length int
	}{
		{name: "pads with zeros", data: []byte{0xAA}, length: 3, want: []byte{0xAA, 0x00, 0x00}},
		{name: "exact length is unchanged", data: []byte{0xAA, 0xBB}, length: 2, want: []byte{0xAA, 0xBB}},
		{name: "longer than length is returned as-is", data: []byte{1, 2, 3}, length: 2, want: []byte{1, 2, 3}},
		{name: "empty input", data: []byte{}, length: 2, want: []byte{0x00, 0x00}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := padTo(tt.data, tt.length); !bytes.Equal(got, tt.want) {
				t.Errorf("padTo() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFormatPayload(t *testing.T) {
	tests := []struct {
		name     string
		encoding PayloadEncoding
		want     string
		data     []byte
	}{
		{
			name:     "text",
			data:     []byte("hello"),
			encoding: EncodingText,
			want:     "hello",
		},
		{
			name:     "json valid",
			data:     []byte(`{"key":"val"}`),
			encoding: EncodingJSON,
			want:     "{\n  \"key\": \"val\"\n}",
		},
		{
			name:     "json invalid bytes fall back to string",
			data:     []byte("not json"),
			encoding: EncodingJSON,
			want:     "not json",
		},
		{
			name:     "fixed treated as hex",
			data:     []byte{0xAB, 0xCD},
			encoding: EncodingFixed,
			want:     "abcd",
		},
		{
			name:     "text that is not UTF-8 becomes hex",
			data:     []byte("a\xff"),
			encoding: EncodingText,
			want:     "61ff",
		},
		{
			name:     "empty bytes",
			data:     []byte{},
			encoding: EncodingText,
			want:     "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatPayload(tt.data, tt.encoding)
			if got != tt.want {
				t.Errorf("FormatPayload() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEncodeText(t *testing.T) {
	tests := []struct {
		name     string
		payload  string
		encoding PayloadEncoding
		want     []byte
		wantErr  bool
	}{
		{
			name:     "text",
			payload:  "hello",
			encoding: EncodingText,
			want:     []byte("hello"),
		},
		{
			name:     "text empty",
			payload:  "",
			encoding: EncodingText,
			want:     []byte(""),
		},
		{
			name:     "json valid object",
			payload:  `{"a":1}`,
			encoding: EncodingJSON,
			want:     []byte(`{"a":1}`),
		},
		{
			name:     "json valid array",
			payload:  `[1,2,3]`,
			encoding: EncodingJSON,
			want:     []byte(`[1,2,3]`),
		},
		{
			name:     "json invalid",
			payload:  "not json",
			encoding: EncodingJSON,
			wantErr:  true,
		},
		{
			name:     "unknown encoding",
			payload:  "data",
			encoding: "unknown",
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := encodeText(tt.payload, tt.encoding)
			if (err != nil) != tt.wantErr {
				t.Fatalf("encodeText() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && !bytes.Equal(got, tt.want) {
				t.Errorf("encodeText() = %v, want %v", got, tt.want)
			}
		})
	}
}
