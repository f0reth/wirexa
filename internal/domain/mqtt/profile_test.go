package mqttdomain

import (
	"errors"
	"net/url"
	"testing"

	cmn "github.com/f0reth/Wirexa/internal/domain"
)

func TestProfile_Validate(t *testing.T) {
	valid := Profile{Name: "Local", Scheme: "mqtt", Host: "localhost", Port: 1883}
	for _, tt := range []struct {
		name  string
		edit  func(p *Profile)
		field string // 空なら正しい
	}{
		{"そのまま", func(*Profile) {}, ""},
		{"名前が空白だけ", func(p *Profile) { p.Name = " " }, "name"},
		{"知らないスキーム", func(p *Profile) { p.Scheme = "http" }, "scheme"},
		{"ホストなし", func(p *Profile) { p.Host = "" }, "host"},
		{"ポート付きのホスト", func(p *Profile) { p.Host = "localhost:1883" }, "host"},
		{"空白を含むホスト", func(p *Profile) { p.Host = "local host" }, "host"},
		{"パス付きのホスト", func(p *Profile) { p.Host = "localhost/mqtt" }, "host"},
		{"利用者名付きのホスト", func(p *Profile) { p.Host = "user@localhost" }, "host"},
		{"IPv4", func(p *Profile) { p.Host = "192.0.2.1" }, ""},
		{"IPv6", func(p *Profile) { p.Host = "::1" }, ""},
		{"角括弧付きの IPv6", func(p *Profile) { p.Host = "[::1]" }, "host"},
		{"ポート 0", func(p *Profile) { p.Port = 0 }, "port"},
		{"最大のポート", func(p *Profile) { p.Port = 65535 }, ""},
		{"大きすぎるポート", func(p *Profile) { p.Port = 65536 }, "port"},
	} {
		p := valid
		tt.edit(&p)
		err := p.Validate()
		got := ""
		if e, ok := errors.AsType[*cmn.ValidationError](err); ok {
			got = e.Field
		}
		if got != tt.field {
			t.Errorf("%s: err %v, want %q", tt.name, err, tt.field)
		}
		if tt.field != "" {
			continue
		}
		if u, parseErr := url.Parse(p.Broker()); parseErr != nil || u.Hostname() != p.Host {
			t.Errorf("%s: %s を読み戻せない: %v", tt.name, p.Broker(), parseErr)
		}
	}
}

func TestProfile_Config(t *testing.T) {
	p := Profile{ID: "1", Name: "n", Scheme: "wss", Host: "::1", Port: 8884, ClientID: "c", Username: "u", Password: "p", UseTLS: true}
	want := ConnectionConfig{Broker: "wss://[::1]:8884", ClientID: "c", Username: "u", Password: "p", UseTLS: true}
	if got := p.Config(); got != want {
		t.Errorf("Config() = %+v, want %+v", got, want)
	}
	for _, scheme := range Schemes {
		p := Profile{Name: "n", Scheme: scheme, Host: "h", Port: DefaultPort(scheme)}
		if err := errors.Join(p.Validate(), ValidateBroker(p.Broker(), true)); err != nil {
			t.Errorf("%s: %v", scheme, err)
		}
	}
}
