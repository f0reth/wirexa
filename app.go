package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	httpapp "github.com/f0reth/Wirexa/internal/application/http"
	mqttapp "github.com/f0reth/Wirexa/internal/application/mqtt"
	"github.com/f0reth/Wirexa/internal/application/serial"
	udpapp "github.com/f0reth/Wirexa/internal/application/udp"
	"github.com/f0reth/Wirexa/internal/domain"
	mqttdomain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	udpdomain "github.com/f0reth/Wirexa/internal/domain/udp"
	"github.com/f0reth/Wirexa/internal/infrastructure"
	httpinfra "github.com/f0reth/Wirexa/internal/infrastructure/http"
	mqttinfra "github.com/f0reth/Wirexa/internal/infrastructure/mqtt"
	"github.com/f0reth/Wirexa/internal/infrastructure/store"
	udpinfra "github.com/f0reth/Wirexa/internal/infrastructure/udp"
	"github.com/f0reth/Wirexa/internal/presentation"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	httpui "github.com/f0reth/Wirexa/internal/presentation/http"
	mqttui "github.com/f0reth/Wirexa/internal/presentation/mqtt"
	udpui "github.com/f0reth/Wirexa/internal/presentation/udp"
)

// ウィンドウの既定・最小サイズ。
const (
	defaultWindowWidth  = 1280
	defaultWindowHeight = 800
	minWindowWidth      = 800
	minWindowHeight     = 600
)

// saveTimeout は、閉じるときに残りの保存を待つ上限。
const saveTimeout = 5 * time.Second

// mqttTimeout は、MQTT の切断を待つ上限。
const mqttTimeout = 3 * time.Second

// httpTimeout は、送信の取り消しと、レスポンスの保存を待つ上限。
const httpTimeout = 5 * time.Second

// app は各層を組み立てたアプリ全体。window は main スレッドだけで触る。
type app struct {
	logger domain.Logger
	store  *store.Store
	// saver は画面からの保存を順に実行する。
	saver      *serial.Queue
	mqtt       *mqttapp.Connections
	http       *httpapp.Requests
	httpClient *httpinfra.Client
	udp        *udpapp.Listener
	window     *mygo.Window
	// outcome は DB をどう開いたか。
	outcome store.Outcome
}

// newApp は保存先を決め、ウィンドウより先に要るものを作る。
func newApp() (*app, error) {
	base, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return nil, fmt.Errorf("failed to get the user data directory: %w", err)
	}
	dir, logs, err := createDataDirs(base)
	if err != nil {
		return nil, err
	}
	mygo.App.SetPath(mygo.PathUserData, dir)
	// PathLogs は PathUserData の変更に付いてこない。MyGo はここに crash.log を書く。
	mygo.App.SetPath(mygo.PathLogs, logs)

	logger, err := infrastructure.NewFileLogger(logs)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize the logger: %w", err)
	}
	logger.Info("app started", "source", "app", "version", mygo.App.Version())

	st, outcome, err := store.Open(context.Background(), dir, logger)
	if err != nil {
		logger.Error("startup failed", "source", "app", "error", err)
		return nil, err
	}
	mygo.App.SetWindowStateStore(windowStates{store: st})
	source, err := theme{store: st}.load()
	if err != nil {
		logger.Error("failed to load the theme", "source", "app", "error", err)
	}
	mygo.Theme.SetSource(source)
	client, err := newHTTPClient(filepath.Base(base))
	if err != nil {
		return nil, errors.Join(err, st.Close())
	}
	if err := client.RemoveLeftovers(); err != nil {
		logger.Error("failed to remove old response files", "source", "http", "error", err)
	}
	return &app{
		logger: logger, store: st, saver: &serial.Queue{}, outcome: outcome,
		http: httpapp.NewRequests(client, logger), httpClient: client,
	}, nil
}

// newHTTPClient は、一時ファイルを利用者のキャッシュの下に置くクライアントを作る。大きくて使い捨てなので、同期されるデータの隣には置かない。
func newHTTPClient(appName string) (*httpinfra.Client, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get the cache directory: %w", err)
	}
	return httpinfra.NewClient(filepath.Join(cache, appName, "v2", "http-sessions")), nil
}

// createDataDirs は base の下に v2 とログのディレクトリを作る。
// v2 の外には Wails 版のデータがあるので触れない。
func createDataDirs(base string) (dir, logs string, err error) {
	dir = filepath.Join(base, "v2")
	logs = filepath.Join(dir, "logs")
	if err := os.MkdirAll(logs, 0o750); err != nil {
		return "", "", fmt.Errorf("failed to create the user data directory: %w", err)
	}
	return dir, logs, nil
}

func (a *app) openWindow() {
	a.reportOutcome()
	mqtt := mqttui.New(func(events mqttdomain.Events) mqttui.Connections {
		a.mqtt = mqttapp.NewConnections(mqttinfra.NewPahoClientFactory(mqttinfra.MQTTClientConfig{}), events, a.logger)
		return a.mqtt
	}, mqttui.Stores{
		Profiles: mqttapp.NewProfiles(a.store.MQTTProfiles()),
		Last:     lastID{a.store, lastProfileKey},
		Presets:  mqttapp.NewPresets(a.store.MQTTPresets()),
	}, async.Go{}, a.saver)
	socket := udpinfra.NewSocket()
	udp := udpui.New(udpapp.NewSender(socket, a.logger), func(events udpdomain.Events) udpui.Listener {
		a.udp = udpapp.NewListener(socket, events, a.logger)
		return a.udp
	}, udpapp.NewTargets(a.store.UDPTargets()), async.Go{}, a.saver)
	http := httpui.New(a.http, fileDialogs{a}, httpui.Stores{
		Nodes: httpapp.NewNodes(a.store.HTTPNodes()),
		Last:  lastID{a.store, lastRequestKey},
	}, async.Go{}, a.saver)
	shell := presentation.NewShell(theme{store: a.store}, a.saver, mqtt, http, udp)
	a.window = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Wirexa",
		Width:     defaultWindowWidth,
		Height:    defaultWindowHeight,
		MinWidth:  minWindowWidth,
		MinHeight: minWindowHeight,
		StateKey:  "main",
		Content:   ui.View(shell.View),
	})
	// ログオフのときは、これが戻るとすぐにプロセスが終わり得る。
	a.window.OnClose(func(*mygo.CloseEvent) {
		http.Save()
		a.flush()
	})
}

// flush は残っている保存を終わらせる。
func (a *app) flush() {
	if !a.saver.Flush(saveTimeout) {
		a.logger.Error("saving did not finish in time", "source", "app")
	}
}

// reportOutcome は、保存データが前回のままでないことを知らせる。気付かずに使い続けると、残してあるファイルから
// 戻す機会を失うので、ウィンドウを開く前に止める。
func (a *app) reportOutcome() {
	var message string
	switch a.outcome {
	case store.Opened:
		return
	case store.Restored:
		message = "The saved data was damaged or missing, so it was restored from the copy made when Wirexa last started. Changes made after that are lost."
	case store.Reset:
		message = "The saved data was damaged and could not be restored, so Wirexa starts empty."
	case store.VersionChanged:
		message = "The saved data is from a different version of Wirexa, so Wirexa starts empty."
	}
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		dir = err.Error()
	}
	if _, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type: mygo.MessageWarning, Message: message, Detail: "Any previous data file is kept in " + dir,
	}); err != nil {
		a.logger.Error("failed to show the data warning", "source", "app", "error", err)
	}
}

// showWindow は二重に起動されたときに、開いているウィンドウを前面に出す。
func (a *app) showWindow() {
	if a.window == nil {
		return // まだ起動中。このあとウィンドウが開く
	}
	if a.window.IsMinimized() {
		a.window.Restore()
	}
	a.window.Focus()
}

// close はウィンドウが閉じた後の後始末をする。終わるまで次の起動が待たされるので、待つ処理には上限を付ける。
func (a *app) close() {
	if a.mqtt != nil && !a.mqtt.Shutdown(mqttTimeout) { // ウィンドウを開く前に終了したときはない。
		a.logger.Error("MQTT connections did not close in time", "source", "app")
	}
	if a.udp != nil {
		a.udp.StopAll()
	}
	if !a.http.Shutdown(httpTimeout) {
		a.logger.Error("HTTP requests did not stop in time", "source", "app")
	}
	a.httpClient.Close()
	if err := a.store.Close(); err != nil {
		a.logger.Error("failed to close the database", "source", "app", "error", err)
	}
	a.logger.Info("app stopped", "source", "app")
}

// quitOnInterrupt は Ctrl+C でアプリを終了する。MyGo は Windows の Ctrl+C を処理しない。
// 2 回目は Go の既定の動作に任せ、すぐに終わる。
func quitOnInterrupt() {
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	go func() {
		<-interrupts
		signal.Stop(interrupts)
		mygo.App.Quit()
	}()
}
