// Package main は Wirexa デスクトップアプリのエントリポイント。
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/egoist/mygo"
)

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return // 起動済みのアプリがウィンドウを前面に出す
	}
	if err := run(); err != nil {
		log.Printf("wirexa: %v", err)
		os.Exit(1)
	}
}

func run() error {
	a, err := newApp()
	if err != nil {
		return reportStartupFailure(err)
	}
	// ログオフのときは Run が戻る前にプロセスが終わり得る。必ず残すものは、ここではなくウィンドウの OnClose で保存する。
	defer a.close()
	mygo.App.OnSecondInstance(func([]string, string) { a.showWindow() })
	mygo.App.WhenReady(a.openWindow)
	quitOnInterrupt()
	return mygo.App.Run()
}

// reportStartupFailure は起動できない理由をダイアログで知らせ、閉じられたら cause を返す。
// GUI アプリにはコンソールがないので、ログに書くだけでは伝わらない。
func reportStartupFailure(cause error) error {
	mygo.App.WhenReady(func() {
		mygo.Dialog.Error("Wirexa could not be started", cause.Error())
		mygo.App.Quit()
	})
	if err := mygo.App.Run(); err != nil {
		return fmt.Errorf("%w (and the dialog failed: %w)", cause, err)
	}
	return cause
}
