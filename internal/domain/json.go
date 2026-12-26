package domain

import "encoding/json/jsontext"

// FormatJSON は data を読みやすく字下げする。JSON でなければ ok は false。
func FormatJSON(data []byte) (formatted string, ok bool) {
	out, err := jsontext.AppendFormat(nil, data, jsontext.WithIndent("  "))
	return string(out), err == nil
}
