package udpdomain

import (
	"errors"
	"testing"

	cmn "github.com/f0reth/Wirexa/internal/domain"
)

func TestFieldTypeByteSize_VariableLength(t *testing.T) {
	for _, ft := range []FieldType{FieldTypeString, FieldTypeBytes, "unknown"} {
		if got := FieldTypeByteSize(ft); got != -1 {
			t.Errorf("FieldTypeByteSize(%q) = %d, want -1", ft, got)
		}
	}
}

func TestSendRequest_Data(t *testing.T) {
	fields := []Field{{Name: "id", Type: FieldTypeUint16, Value: "258"}, {Name: "s", Type: FieldTypeString, Length: 3, Value: "ab"}}
	tests := []struct {
		name      string
		want      string
		wantField string // 空でなければ、この項目の ValidationError になる
		req       SendRequest
	}{
		{name: "text", req: SendRequest{Host: "h", Port: 1, Encoding: EncodingText, Payload: "hi"}, want: "hi"},
		{name: "json", req: SendRequest{Host: "h", Port: 65535, Encoding: EncodingJSON, Payload: `{"a": 1}`}, want: `{"a": 1}`},
		{name: "fixed big", req: SendRequest{Host: "h", Port: 9, Encoding: EncodingFixed, Endianness: EndiannessBig, Fields: fields}, want: "\x01\x02ab\x00"},
		{name: "fixed little", req: SendRequest{Host: "h", Port: 9, Encoding: EncodingFixed, Endianness: EndiannessLittle, Fields: fields}, want: "\x02\x01ab\x00"},
		{name: "選んでいない形式の入力は使わない", req: SendRequest{Host: "h", Port: 9, Encoding: EncodingText, Payload: "p", Fields: fields}, want: "p"},
		{name: "no host", req: SendRequest{Port: 9, Encoding: EncodingText}, wantField: "host"},
		{name: "port 0", req: SendRequest{Host: "h", Encoding: EncodingText}, wantField: "port"},
		{name: "port -1", req: SendRequest{Host: "h", Port: -1, Encoding: EncodingText}, wantField: "port"},
		{name: "port 65536", req: SendRequest{Host: "h", Port: 65536, Encoding: EncodingText}, wantField: "port"},
		{name: "invalid json", req: SendRequest{Host: "h", Port: 9, Encoding: EncodingJSON, Payload: "{"}, wantField: "payload"},
		{name: "no fields", req: SendRequest{Host: "h", Port: 9, Encoding: EncodingFixed}, wantField: "fields"},
		{name: "unknown encoding", req: SendRequest{Host: "h", Port: 9, Encoding: "bogus"}, wantField: "encoding"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.req.Data()
			if tt.wantField != "" {
				if ve, ok := errors.AsType[*cmn.ValidationError](err); !ok || ve.Field != tt.wantField {
					t.Fatalf("Data() error = %v, want ValidationError on %s", err, tt.wantField)
				}
				return
			}
			if err != nil || string(got) != tt.want {
				t.Errorf("Data() = %q %v, want %q", got, err, tt.want)
			}
		})
	}
}
