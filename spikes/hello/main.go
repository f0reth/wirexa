// Package main は MyGo の native UI と SQLite が CI と配布物で動くかを確かめるスパイク (S1)。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sqlite"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var page = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(16), s.Padding(24))

// view は DB の状態と、押した回数を出す。
func view(status string) func() {
	return func() {
		count := ui.NewSignal(0)
		ui.Column().Style(page).Children(func() {
			ui.Text(status)
			ui.Textf("%d", count)
			ui.PrimaryButton("Increment").OnClick(func() {
				count.Update(func(n int) int { return n + 1 })
			})
		})
	}
}

// recordLaunch は path の DB に起動を 1 件記録し、SQLite の版と累計の起動回数を返す。
func recordLaunch(ctx context.Context, path string) (version string, launches int64, err error) {
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		return "", 0, fmt.Errorf("open: %w", err)
	}
	defer func() {
		if cerr := db.Close(); err == nil {
			err = cerr
		}
	}()
	if _, err = db.Execute(ctx, "CREATE TABLE IF NOT EXISTS launch (id INTEGER PRIMARY KEY) STRICT"); err != nil {
		return "", 0, err
	}
	if _, err = db.Execute(ctx, "INSERT INTO launch DEFAULT VALUES"); err != nil {
		return "", 0, err
	}
	rows, err := db.Query(ctx, "SELECT sqlite_version(), count(*) FROM launch")
	if err != nil {
		return "", 0, err
	}
	version, okVersion := rows.Values[0][0].(string)
	launches, okLaunches := rows.Values[0][1].(int64)
	if !okVersion || !okLaunches {
		return "", 0, fmt.Errorf("unexpected row: %v", rows.Values[0])
	}
	return version, launches, nil
}

// check は path の DB を使えるかを確かめ、結果を path + ".txt" に書く。
// GUI アプリの標準出力は見えないので、CI はこのファイルと終了コードを見る。
func check(path string) error {
	version, launches, err := recordLaunch(context.Background(), path)
	result := fmt.Sprintf("sqlite=%s launches=%d err=%v\n", version, launches, err)
	if werr := os.WriteFile(path+".txt", []byte(result), 0o600); werr != nil {
		return werr
	}
	return err
}

func main() {
	checkPath := flag.String("check", "", "ウィンドウを開かずに、このパスの DB を確かめて終わる")
	flag.Parse()
	if *checkPath != "" {
		if err := check(*checkPath); err != nil {
			log.Fatal(err)
		}
		return
	}

	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:    "Wirexa Spike Hello",
			Width:    480,
			Height:   320,
			StateKey: "main",
			Content:  ui.View(view(launchStatus())),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// launchStatus はユーザーデータの DB に起動を記録し、画面に出す文にする。
func launchStatus() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "user data: " + err.Error()
	}
	version, launches, err := recordLaunch(context.Background(), filepath.Join(dir, "spike.db"))
	if err != nil {
		return "SQLite: " + err.Error()
	}
	return fmt.Sprintf("SQLite %s, launches: %d", version, launches)
}
