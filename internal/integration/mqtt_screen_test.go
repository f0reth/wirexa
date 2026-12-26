//go:build integration

package integration

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	mqttapp "github.com/f0reth/Wirexa/internal/application/mqtt"
	"github.com/f0reth/Wirexa/internal/application/serial"
	mqttdomain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	mqttinfra "github.com/f0reth/Wirexa/internal/infrastructure/mqtt"
	"github.com/f0reth/Wirexa/internal/infrastructure/store"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	mqttui "github.com/f0reth/Wirexa/internal/presentation/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/uitest"
	"github.com/f0reth/Wirexa/internal/testutil"
)

type noLastProfile struct{}

func (noLastProfile) Load() (string, error) { return "", nil }
func (noLastProfile) Save(string) error     { return nil }

// screen は本物の保存先とブローカーにつながった MQTT の画面。
type screen struct {
	*ui.Tester
	t *testing.T
}

// wait は name の要素か文字が見えるまで待つ。
func (x *screen) wait(name string) {
	x.t.Helper()
	for end := time.Now().Add(mqttWait); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		x.Frame()
		if _, ok := x.AccessNamed(name); ok || x.HasText(name) {
			return
		}
	}
	x.t.Fatalf("%q が見えない: %q", name, x.Texts())
}

func (x *screen) press(names ...string) {
	x.t.Helper()
	for _, name := range names {
		x.wait(name)
		if err := x.Click(name); err != nil {
			x.t.Fatal(err)
		}
		x.Frame()
	}
}

func (x *screen) fill(name, text string) {
	x.t.Helper()
	x.press(name)
	x.Command("selectAll")
	x.Type(text)
	x.Frame()
}

// 画面の操作だけで、つなぐ・購読する・発行する・スキャンする・つなぎ直すができる。
func TestMQTT_Screen(t *testing.T) {
	b := startBroker(t, "127.0.0.1:0", nil)
	st, _, err := store.Open(t.Context(), t.TempDir(), testutil.NoopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	port, err := strconv.Atoi(b.tcp[strings.LastIndex(b.tcp, ":")+1:])
	if err != nil {
		t.Fatal(err)
	}
	config := mqttdomain.Profile{Name: "Local", Scheme: "tcp", Host: "127.0.0.1", Port: port}
	profiles := mqttapp.NewProfiles(st.MQTTProfiles())
	if _, saveErr := profiles.Save(t.Context(), config); saveErr != nil {
		t.Fatal(saveErr)
	}
	saver := &serial.Queue{}
	t.Cleanup(func() { saver.Flush(mqttWait) })
	var conns *mqttapp.Connections
	sc := mqttui.New(func(events mqttdomain.Events) mqttui.Connections {
		conns = mqttapp.NewConnections(mqttinfra.NewPahoClientFactory(mqttinfra.MQTTClientConfig{}), events, testutil.NoopLogger{})
		return conns
	}, mqttui.Stores{Profiles: profiles, Last: noLastProfile{}, Presets: mqttapp.NewPresets(st.MQTTPresets())}, async.Go{}, saver)
	t.Cleanup(func() { conns.Shutdown(mqttShutdown) })
	x := &screen{uitest.New(sc.Sidebar, sc.Main), t}

	x.press("Local", "Connect")
	x.wait("Disconnect")
	x.fill("Topic", "room/+")
	x.press("Subscribe to the topic")
	x.wait("Mute room/+")
	x.press("Scan for topics")
	x.press("Publish")
	x.fill("Publish topic", "room/1")
	x.fill("Payload", `{"on":true}`)
	x.press("Publish message")
	x.wait("Published to room/1")
	x.press("Subscribe")
	x.wait(`{"on":true}`)

	b.close()
	x.wait("Reconnecting…")
	b = b.restart(t, nil)
	x.wait("Connected")
	for end := time.Now().Add(mqttWait); b.subscriptions() == 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
	}
	if err := b.Publish("room/2", []byte("after restart"), false, 0); err != nil {
		t.Fatal(err)
	}
	x.wait("after restart")
	// 再起動でスキャンは止まっている。もう一度始めて、流れたトピックを見つける。
	x.press("Scan for topics")
	x.wait("Stop scanning")
	for end := time.Now().Add(mqttWait); b.subscriptions() < 2 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
	}
	if err := b.Publish("other/topic", nil, false, 0); err != nil {
		t.Fatal(err)
	}
	x.wait("Subscribe to other/topic")
	x.press("Disconnect")
	x.wait("Connect")
	x.wait("Disconnected")
}
