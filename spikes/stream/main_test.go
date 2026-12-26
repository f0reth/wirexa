package main

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// manual は予約された flush を溜め、テストから呼べるようにする。
type manual struct{ flushes []func() }

func (m *manual) schedule(flush func()) { m.flushes = append(m.flushes, flush) }

func (m *manual) run() {
	pending := m.flushes
	m.flushes = nil
	for _, flush := range pending {
		flush()
	}
}

func TestQueueSchedulesOnceAndDropsNewest(t *testing.T) {
	m := &manual{}
	var got []int
	q := &queue[int]{limit: 3, schedule: m.schedule, apply: func(items []int) { got = append(got, items...) }}
	for i := range 5 {
		q.push(i)
	}
	if len(m.flushes) != 1 {
		t.Errorf("予約 %d 回", len(m.flushes))
	}
	m.run()
	if !slices.Equal(got, []int{0, 1, 2}) || q.droppedCount() != 2 {
		t.Errorf("got %v, dropped %d", got, q.droppedCount())
	}
	q.push(9)
	m.run()
	if !slices.Equal(got, []int{0, 1, 2, 9}) {
		t.Errorf("次の回に反映されない: %v", got)
	}
}

func TestQueueConcurrentPush(t *testing.T) {
	var mu sync.Mutex
	total := 0
	q := &queue[int]{limit: 1 << 20, apply: func(items []int) { mu.Lock(); total += len(items); mu.Unlock() }}
	q.schedule = func(flush func()) { go flush() }
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range 2000 {
				q.push(i)
			}
		})
	}
	wg.Wait()
	for range 1000 {
		mu.Lock()
		n := total
		mu.Unlock()
		if n == 16000 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Errorf("反映 %d 件", total)
}

func TestAppendCapped(t *testing.T) {
	for _, tc := range []struct{ old, added, want []int }{
		{nil, []int{1}, []int{1}},
		{[]int{1, 2}, []int{3}, []int{1, 2, 3}},
		{[]int{1, 2, 3}, []int{4, 5}, []int{3, 4, 5}},
		{[]int{1, 2, 3}, []int{4, 5, 6, 7}, []int{5, 6, 7}},
	} {
		if got := appendCapped(tc.old, tc.added, 3); !slices.Equal(got, tc.want) {
			t.Errorf("appendCapped(%v, %v) = %v, want %v", tc.old, tc.added, got, tc.want)
		}
	}
}

func fill(a *app, m *manual, tt *ui.Tester, from, n int) {
	for i := range n {
		a.queue.push(newMessage(from + i))
	}
	m.run()
	tt.Frame()
}

func TestFollowsEndAndStaysWhenScrolledAway(t *testing.T) {
	m := &manual{}
	a := newApp(m.schedule)
	tt := ui.NewTester(a.view, 900, 760)
	fill(a, m, tt, 0, maxHistory)
	fill(a, m, tt, maxHistory, 100)
	if _, last := a.list.Visible(); last != maxHistory || !a.list.AtEnd() {
		t.Fatalf("末尾を追わない: last=%d", last)
	}

	tt.Scroll(ui.Point{X: 400, Y: 400}, 0, -3000)
	tt.Frame()
	first, _ := a.list.Visible()
	top := a.visible.Peek()[first].ID
	// 上限に達しているので、足した分だけ古い行が上から消える。
	fill(a, m, tt, maxHistory+100, 500)
	tt.Frame()
	first, _ = a.list.Visible()
	if got := a.visible.Peek()[first].ID; got != top {
		t.Errorf("見ていた行が動いた: %d → %d", top, got)
	}
	if a.list.AtEnd() {
		t.Error("離れたのに末尾へ戻った")
	}
}

func TestFlushCost(t *testing.T) {
	m := &manual{}
	a := newApp(m.schedule)
	tt := ui.NewTester(a.view, 900, 760)
	fill(a, m, tt, 0, maxHistory)
	for _, filter := range []string{"", "sensors/7/"} {
		a.filter.Set(filter)
		tt.Frame()
		start := time.Now()
		const n = 50
		for i := range n {
			fill(a, m, tt, 10000+i*25, 25)
		}
		t.Logf("絞り込み %q: 1 回の反映と描画 %v", filter, time.Since(start)/n)
	}
}
