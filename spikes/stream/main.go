// Package main は高頻度の受信を表示しても操作が引っかからないかを確かめるスパイク (S4)。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	maxHistory = 5000
	maxQueued  = 5000
	rowHeight  = 56
)

var (
	page  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8), s.Padding(12))
	bar   = s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))
	cell  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center), s.Padding(4, 8))
	muted = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
)

// message は受信した 1 件。
type message struct {
	ID      int
	Topic   string
	Payload string
	At      time.Time
}

// app は画面の状態。main スレッドだけで触る。queue だけは受信側からも触る。
type app struct {
	history *ui.Signal[[]message]
	filter  *ui.Signal[string]
	visible *ui.Memo[[]message]
	chosen  *ui.Signal[int]
	rate    *ui.Signal[int]
	queue   *queue[message]
	list    *ui.ListElement[message, int]
	flushes int
	setRate func(perSecond int)
}

func newApp(schedule func(flush func())) *app {
	a := &app{
		history: ui.NewSignalFunc([]message(nil), nil),
		filter:  ui.NewSignal(""),
		chosen:  ui.NewSignal(-1),
		rate:    ui.NewSignal(0),
		setRate: func(int) {},
	}
	a.queue = &queue[message]{limit: maxQueued, schedule: schedule, apply: a.apply}
	return a
}

func (a *app) apply(items []message) {
	a.flushes++
	a.history.Set(appendCapped(a.history.Peek(), items, maxHistory))
}

func (a *app) view() {
	a.visible = ui.NewMemoFunc(func() []message {
		all, want := a.history.Get(), a.filter.Get()
		if want == "" {
			return all
		}
		out := make([]message, 0, len(all))
		for i := range all {
			if strings.Contains(all[i].Topic, want) {
				out = append(out, all[i])
			}
		}
		return out
	}, nil)

	ui.Column().Style(page).Children(func() {
		ui.Row().Style(bar).Children(func() {
			for _, r := range []int{0, 500, 5000, 20000} {
				ui.Button(fmt.Sprintf("%d 件/秒", r)).OnClick(func() { a.rate.Set(r); a.setRate(r) })
			}
			ui.TextInput(a.filter).Placeholder("トピックで絞り込む").Label("Filter").Style(s.Grow(1))
			ui.Button("最新へ").OnClick(func() { a.list.ScrollToEnd() })
		})
		a.list = ui.List(a.visible, func(m message) int { return m.ID }, func(m message, _ ui.ListRow) {
			ui.Column().Style(cell).Children(func() {
				ui.Text(m.Topic+"   "+m.At.Format("15:04:05.000")).Style(muted, s.NoWrap(true))
				ui.Text(m.Payload).Style(s.NoWrap(true))
			})
		}).RowHeight(rowHeight).Select(a.chosen).FollowEnd().Label("Messages")
		a.list.Style(s.Width(s.Fill), s.Grow(1))
		ui.Text(func() string {
			return fmt.Sprintf("%d 件/秒  履歴 %d 件  表示 %d 件  末尾を追従: %t",
				a.rate.Get(), len(a.history.Get()), len(a.visible.Get()), a.list.AtEnd())
		}).Style(muted)
	})
}

func newMessage(id int) message {
	return message{
		ID:      id,
		Topic:   fmt.Sprintf("sensors/%d/temperature", id%50),
		Payload: fmt.Sprintf(`{"id": %d, "value": %d.%d, "unit": "℃"}`, id, 20+id%10, id%7),
		At:      time.Now(),
	}
}

// produce は ctx が切れるまで、毎秒 rate 件を push する。
func produce(ctx context.Context, rate int, nextID *int, push func(message)) {
	const tick = 5 * time.Millisecond
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	start, sent := time.Now(), 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for due := int(time.Since(start).Seconds() * float64(rate)); sent < due; sent++ {
				push(newMessage(*nextID))
				*nextID++
			}
		}
	}
}

// bench は毎秒 rate 件を流しながら main スレッドの待ち時間を測り、結果を path に書いて終了する。
// 待ち時間は、操作 (クリックや打鍵) が処理され始めるまでの遅れに当たる。
func (a *app) bench(win *mygo.Window, rate int, length time.Duration, path string) {
	time.Sleep(time.Second) // 起動直後の処理を除く。
	ctx, cancel := context.WithCancel(context.Background())
	id := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		produce(ctx, rate, &id, a.queue.push)
	}()

	var waits []time.Duration
	for end := time.Now().Add(length); time.Now().Before(end); time.Sleep(7 * time.Millisecond) {
		start, ran := time.Now(), make(chan struct{})
		win.Update(func() { close(ran) })
		<-ran
		waits = append(waits, time.Since(start))
	}
	cancel()
	<-done
	time.Sleep(300 * time.Millisecond)

	result := make(chan string, 1)
	win.Update(func() {
		h := a.history.Peek()
		last := -1
		if len(h) > 0 {
			last = h[len(h)-1].ID
		}
		result <- fmt.Sprintf("sent=%d last=%d history=%d dropped=%d flushes=%d", id, last, len(h), a.queue.droppedCount(), a.flushes)
	})
	slices.Sort(waits)
	at := func(p float64) time.Duration { return waits[int(p*float64(len(waits)-1))].Round(10 * time.Microsecond) }
	out := fmt.Sprintf("rate=%d p50=%v p99=%v max=%v n=%d %s\n", rate, at(0.5), at(0.99), at(1), len(waits), <-result)
	if err := os.WriteFile(path, []byte(out), 0o600); err != nil {
		log.Print(err)
	}
	mygo.App.Quit()
}

func main() {
	interval := flag.Duration("interval", 50*time.Millisecond, "まとめて反映する間隔")
	benchRate := flag.Int("bench", 0, "毎秒この件数を流して計測し、終了する")
	length := flag.Duration("length", 5*time.Second, "計測の長さ")
	out := flag.String("out", "bench.txt", "計測結果の書き出し先")
	flag.Parse()

	var win *mygo.Window
	a := newApp(func(flush func()) {
		time.AfterFunc(*interval, func() { win.Update(flush) })
	})
	nextID := 0
	stop := func() {}
	a.setRate = func(rate int) {
		stop()
		if rate == 0 {
			stop = func() {}
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		stop = func() { cancel(); <-done }
		go func() {
			defer close(done)
			produce(ctx, rate, &nextID, a.queue.push)
		}()
	}
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{Title: "Wirexa Spike Stream", Width: 900, Height: 760, Content: ui.View(a.view)})
		if *benchRate > 0 {
			go a.bench(win, *benchRate, *length, *out)
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
