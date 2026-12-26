package async

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		text := ui.NewSignal("idle")
		release := make(chan struct{})
		tt := ui.NewTester(func() {
			c := ui.Current()
			ui.Text(text)
			ui.Button("Run").OnClick(func() {
				text.Set("running")
				Run(c, Go{}, func() (string, error) {
					<-release
					return "partial", errors.New("broken")
				}, func(v string, err error) { text.Set(v + " " + err.Error()) })
			})
		}, 300, 200)
		tt.Click("Run")
		synctest.Wait()
		tt.Frame()
		if !tt.HasText("running") {
			t.Errorf("処理中の表示がない: %q", tt.Texts())
		}
		close(release)
		synctest.Wait()
		tt.Frame()
		if !tt.HasText("partial broken") {
			t.Errorf("結果が届かない: %q", tt.Texts())
		}
	})
}

type batch struct {
	items   []int
	dropped int
}

// mainThread は、渡された関数を run を呼んだ goroutine で実行する。
type mainThread chan func()

func (m mainThread) post(f func()) { m <- f }

// run は d だけ時間を進め、その間に渡された関数を実行する。
func (m mainThread) run(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
	for len(m) > 0 {
		(<-m)()
	}
}

func TestQueue_AppliesTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var got []batch
		m := make(mainThread, 10)
		q := NewQueue(3, m.post, func(items []int, dropped int) { got = append(got, batch{items, dropped}) })
		for i := range 5 {
			q.Push(i)
		}
		q.PushAlways(99)
		m.run(Interval - time.Millisecond)
		if len(got) != 0 {
			t.Fatalf("早すぎる: %v", got)
		}
		m.run(time.Millisecond)
		if len(got) != 1 || !slices.Equal(got[0].items, []int{0, 1, 2, 99}) || got[0].dropped != 2 {
			t.Fatalf("got %+v", got)
		}
		// 反映した後は、空の状態からまた溜める。何も届かなければ反映しない。
		m.run(10 * Interval)
		q.Push(5)
		m.run(10 * Interval)
		if len(got) != 2 || !slices.Equal(got[1].items, []int{5}) || got[1].dropped != 0 {
			t.Errorf("got %+v", got)
		}
	})
}

// 反映している間に届いたものも失わない。
func TestQueue_ConcurrentPush(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		total := 0
		m := make(mainThread, 100)
		q := NewQueue(1<<20, m.post, func(items []int, dropped int) { total += len(items) + dropped })
		for range 8 {
			go func() {
				for i := range 500 {
					q.Push(i)
					time.Sleep(time.Millisecond)
				}
			}()
		}
		for range 100 {
			m.run(7 * time.Millisecond)
		}
		if total != 4000 {
			t.Errorf("反映 %d 件", total)
		}
	})
}

func TestPrepend(t *testing.T) {
	for _, tc := range []struct{ old, added, want []int }{
		{nil, nil, nil},
		{nil, []int{1}, []int{1}},
		{[]int{2, 1}, []int{3}, []int{3, 2, 1}},
		{[]int{3, 2, 1}, []int{4, 5}, []int{5, 4, 3}},
		{[]int{3, 2, 1}, []int{4, 5, 6, 7}, []int{7, 6, 5}},
	} {
		if got := Prepend(tc.old, tc.added, 3); !slices.Equal(got, tc.want) {
			t.Errorf("Prepend(%v, %v) = %v, want %v", tc.old, tc.added, got, tc.want)
		}
	}
}
