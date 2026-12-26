// Package main は Wirexa デスクトップアプリのエントリポイント。
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// ウィンドウの既定・最小サイズ。
const (
	defaultWindowWidth  = 1280
	defaultWindowHeight = 800
	minWindowWidth      = 800
	minWindowHeight     = 600
)

// useV2Dir は保存先をユーザーデータの下の v2 にする。その外には Wails 版のデータがあるので触れない。
func useV2Dir() error {
	base, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return fmt.Errorf("failed to get the user data directory: %w", err)
	}
	dir := filepath.Join(base, "v2")
	logs := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logs, 0o750); err != nil {
		return fmt.Errorf("failed to create the user data directory: %w", err)
	}
	mygo.App.SetPath(mygo.PathUserData, dir)
	// PathLogs は PathUserData の変更に付いてこない。MyGo はここに crash.log を書く。
	mygo.App.SetPath(mygo.PathLogs, logs)
	return nil
}

func main() {
	if err := useV2Dir(); err != nil {
		log.Fatal(err)
	}
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "Wirexa",
			Width:     defaultWindowWidth,
			Height:    defaultWindowHeight,
			MinWidth:  minWindowWidth,
			MinHeight: minWindowHeight,
			Content:   ui.View(func() {}),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
