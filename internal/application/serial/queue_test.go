package serial

import (
	"slices"
	"sync"
	"testing"
	"time"
)

func TestQueue_RunsInOrder(t *testing.T) {
	var q Queue
	var got, want []int
	for i := range 1000 {
		q.Do(func() { got = append(got, i) }) // 並行に動けば -race が見つける。
		want = append(want, i)
	}
	if !q.Flush(5 * time.Second) {
		t.Fatal("終わらない")
	}
	if !slices.Equal(got, want) {
		t.Errorf("順序が変わった: %v", got)
	}
	q.Do(func() { got = append(got, -1) }) // 空になった後も続けて使える。
	q.Flush(5 * time.Second)
	if got[len(got)-1] != -1 {
		t.Error("空になった後の処理が動かない")
	}
}

func TestQueue_ConcurrentDo(t *testing.T) {
	var q Queue
	var wg sync.WaitGroup
	total := 0
	for range 8 {
		wg.Go(func() {
			for range 500 {
				q.Do(func() { total++ })
			}
		})
	}
	wg.Wait()
	if !q.Flush(5*time.Second) || total != 4000 {
		t.Errorf("total %d", total)
	}
}

// 処理が戻らなくても、Do も Flush も固まらない。
func TestQueue_FlushTimesOut(t *testing.T) {
	var q Queue
	release := make(chan struct{})
	q.Do(func() { <-release })
	if q.Flush(20 * time.Millisecond) {
		t.Error("終わっていないのに true")
	}
	close(release)
	if !q.Flush(5 * time.Second) {
		t.Error("終わらない")
	}
}
