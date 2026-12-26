// Package main は、どの終わり方でも下書きが保存され、App.Run が戻るかを確かめるスパイク (S6)。
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// pendingWrites は、終わる直前に保存待ちにしておく件数。
	pendingWrites = 50
	lastDraft     = "last draft"
)

// journal は起きたことを順にファイルへ書く。プロセスが突然終わっても残る。
type journal struct {
	file *os.File
	mu   sync.Mutex
}

func (j *journal) add(format string, args ...any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if _, err := fmt.Fprintf(j.file, format+"\n", args...); err != nil {
		log.Print(err)
	}
}

func run(dir string, selfQuit, handleSignal bool) error {
	file, err := os.Create(filepath.Join(dir, "journal.txt")) //nolint:gosec // スパイクの出力先は引数で受け取る
	if err != nil {
		return err
	}
	defer file.Close() //nolint:errcheck // 書いた内容は確かめる側が読む
	j := &journal{file: file}
	st, err := openStore(filepath.Join(dir, "draft.db"))
	if err != nil {
		return err
	}
	report := func(err error) {
		if err != nil {
			j.add("save failed: %v", err)
		}
	}

	if handleSignal {
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt)
		go func() {
			<-signals
			j.add("signal")
			mygo.App.Quit()
		}()
	}

	var win *mygo.Window
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) { j.add("before quit sessionEnding=%t", e.SessionEnding) })
	mygo.App.OnQuit(func() { j.add("on quit") })
	mygo.App.WhenReady(func() {
		draft := ui.NewSignal("")
		win = mygo.NewWindow(mygo.WindowOptions{
			Title: "Wirexa Spike Quit", Width: 480, Height: 240,
			Content: ui.View(func() {
				ui.Column().Style(s.Padding(24), s.Gap(12)).Children(func() {
					ui.Text("下書き (閉じるときに保存する)")
					ui.TextInput(draft).Label("Draft")
				})
			}),
		})
		win.OnClose(func(e *mygo.CloseEvent) {
			j.add("close quitting=%t", e.Quitting)
			st.save(draft.Peek(), report)
			st.flush()
			j.add("saved")
		})
		// 受信が続いている状態をまねて、終わるまで画面を更新し続ける。
		go func() {
			for {
				win.Update(func() {})
				time.Sleep(time.Millisecond)
			}
		}()
		time.AfterFunc(500*time.Millisecond, func() {
			win.Update(func() {
				draft.Set(lastDraft)
				for i := range pendingWrites {
					st.save(strconv.Itoa(i), report)
				}
				j.add("armed")
				if selfQuit {
					go mygo.App.Quit()
				}
			})
		})
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	j.add("run returned")

	ran := make(chan struct{})
	win.Update(func() { close(ran) })
	j.add("update returned")
	select {
	case <-ran:
		j.add("update ran")
	case <-time.After(200 * time.Millisecond):
		j.add("update never ran")
	}
	if err := st.close(); err != nil {
		return err
	}
	j.add("clean exit")
	return nil
}

func main() {
	dir := flag.String("dir", ".", "DB と記録を書くディレクトリ")
	selfQuit := flag.Bool("quit", false, "準備ができたら App.Quit を呼ぶ")
	handleSignal := flag.Bool("signal", true, "Ctrl+C で App.Quit を呼ぶ")
	flag.Parse()
	if err := run(*dir, *selfQuit, *handleSignal); err != nil {
		log.Fatal(err)
	}
}
