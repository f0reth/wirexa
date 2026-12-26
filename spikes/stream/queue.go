package main

import "sync"

// queue は受信した値を溜め、まとめて反映する。push はどの goroutine からでも呼べて、待たない。
type queue[T any] struct {
	// schedule は flush を少し後に main スレッドで呼ぶ。溜まり始めに 1 回だけ呼ばれる。
	schedule func(flush func())
	// apply は溜まった値を受け取る。main スレッドで呼ばれる。
	apply   func(items []T)
	limit   int
	items   []T
	dropped int
	pending bool
	mu      sync.Mutex
}

// push は v を溜める。上限に達していれば v を捨てる。
func (q *queue[T]) push(v T) {
	q.mu.Lock()
	if len(q.items) >= q.limit {
		q.dropped++
	} else {
		q.items = append(q.items, v)
	}
	first := !q.pending
	q.pending = true
	q.mu.Unlock()
	if first {
		q.schedule(q.flush)
	}
}

func (q *queue[T]) flush() {
	q.mu.Lock()
	items := q.items
	q.items = nil
	q.pending = false
	q.mu.Unlock()
	q.apply(items)
}

func (q *queue[T]) droppedCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.dropped
}

// appendCapped は old の後ろに added を足し、limit を超えた分を古い方から捨てた新しいスライスを返す。
func appendCapped[T any](old, added []T, limit int) []T {
	if len(added) >= limit {
		return append([]T(nil), added[len(added)-limit:]...)
	}
	keep := min(len(old), limit-len(added))
	out := make([]T, 0, keep+len(added))
	out = append(out, old[len(old)-keep:]...)
	return append(out, added...)
}
