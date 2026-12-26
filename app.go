package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/f0reth/Wirexa/internal/domain"
	"github.com/f0reth/Wirexa/internal/infrastructure"
)

// ウィンドウの既定・最小サイズ。
const (
	defaultWindowWidth  = 1280
	defaultWindowHeight = 800
	minWindowWidth      = 800
	minWindowHeight     = 600
)

// app は各層を組み立てたアプリ全体。window は main スレッドだけで触る。
type app struct {
	logger domain.Logger
	window *mygo.Window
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
	return &app{logger: logger}, nil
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
	a.window = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Wirexa",
		Width:     defaultWindowWidth,
		Height:    defaultWindowHeight,
		MinWidth:  minWindowWidth,
		MinHeight: minWindowHeight,
		Content:   ui.View(func() {}),
	})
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
