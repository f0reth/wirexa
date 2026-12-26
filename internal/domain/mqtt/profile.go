package mqttdomain

import (
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	cmn "github.com/f0reth/Wirexa/internal/domain"
)

// Schemes はプロファイルで選べるスキーム。表示する順に並ぶ。
var Schemes = []string{"mqtt", "mqtts", "tcp", "ws", "wss"}

// DefaultPort は scheme でふつう使われるポートを返す。
func DefaultPort(scheme string) int {
	switch scheme {
	case "mqtts":
		return 8883
	case "ws":
		return 9001
	case "wss":
		return 8884
	default:
		return 1883
	}
}

// Profile は名前を付けて保存した接続先。
type Profile struct {
	ID       string
	Name     string
	Scheme   string
	Host     string
	ClientID string // 空なら接続のたびに作る
	Username string
	Password string
	Port     int
	UseTLS   bool
}

// Validate は保存して接続に使える内容かを確かめる。
func (p *Profile) Validate() error {
	switch {
	case strings.TrimSpace(p.Name) == "":
		return &cmn.ValidationError{Field: "name", Message: "is required"}
	case !slices.Contains(Schemes, p.Scheme):
		return &cmn.ValidationError{Field: "scheme", Message: "must be one of " + strings.Join(Schemes, ", ")}
	case p.Host == "":
		return &cmn.ValidationError{Field: "host", Message: "is required"}
	case !validHost(p.Host):
		return &cmn.ValidationError{Field: "host", Message: "must be a host name or an IP address, without a port or a path"}
	case p.Port < 1 || p.Port > 65535:
		return &cmn.ValidationError{Field: "port", Message: "must be 1-65535"}
	}
	return nil
}

// validHost は、URL に組み立てたときに host がホストの部分だけになるかを返す。
func validHost(host string) bool {
	if strings.Contains(host, ":") {
		_, err := netip.ParseAddr(host)
		return err == nil && !strings.Contains(host, "%")
	}
	return !strings.ContainsAny(host, " \t\r\n/\\?#@%[]")
}

// Broker はブローカーの URL を返す。
func (p *Profile) Broker() string {
	return p.Scheme + "://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
}

// Config は接続の設定を返す。
func (p *Profile) Config() ConnectionConfig {
	return ConnectionConfig{
		Broker: p.Broker(), ClientID: p.ClientID, Username: p.Username, Password: p.Password, UseTLS: p.UseTLS,
	}
}

// Preset は名前を付けて保存した発行の内容。書きかけのものも保存するので、トピックは誤っていてもよい。
type Preset struct {
	ID      string
	Name    string
	Topic   string
	Payload string
	QoS     byte
	Retain  bool
}

// Validate は保存できる内容かを確かめる。
func (p *Preset) Validate() error { return ValidateQoS(p.QoS) }
