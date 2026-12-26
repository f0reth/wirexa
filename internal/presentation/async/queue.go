package async

import (
	"slices"
	"sync"
	"time"
)

// Interval は、溜まり始めてから反映するまでの時間。
const Interval = 50 * time.Millisecond

// Queue は頻繁に起きる出来事を溜め、まとめて画面に反映する。
// Push と PushAlways はどの goroutine からでも呼べて、呼び出し元を待たせない。
type Queue[T any] struct {
	post    func(func())
	apply   func(items []T, dropped int)
	limit   int
	items   []T
	dropped int
	pending bool
	mu      sync.Mutex
}

// NewQueue は Queue を作る。post は渡された関数を main スレッドで実行し、
// apply はそこで、溜まった分と、溜めきれずに捨てた件数を受け取る。
func NewQueue[T any](limit int, post func(func()), apply func(items []T, dropped int)) *Queue[T] {
	return &Queue[T]{limit: limit, post: post, apply: apply}
}

// Push は v を溜める。上限に達していれば v を捨てる。
func (q *Queue[T]) Push(v T) { q.push(v, false) }

// PushAlways は、上限に達していても v を溜める。状態の変化のように、捨てると画面が食い違うものに使う。
func (q *Queue[T]) PushAlways(v T) { q.push(v, true) }

func (q *Queue[T]) push(v T, always bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if always || len(q.items) < q.limit {
		q.items = append(q.items, v)
	} else {
		q.dropped++
	}
	if !q.pending {
		q.pending = true
		time.AfterFunc(Interval, func() { q.post(q.flush) })
	}
}

func (q *Queue[T]) flush() {
	q.mu.Lock()
	items, dropped := q.items, q.dropped
	q.items, q.dropped, q.pending = nil, 0, false
	q.mu.Unlock()
	q.apply(items, dropped)
}

// Prepend は、added を新しいものが先頭になるように old の前へ加えた、新しいスライスを返す。
// added は古い順に渡す。limit を超えた分は古いものから捨てる。
func Prepend[T any](old, added []T, limit int) []T {
	added = added[max(0, len(added)-limit):]
	keep := min(len(old), limit-len(added))
	out := make([]T, 0, len(added)+keep)
	for _, v := range slices.Backward(added) {
		out = append(out, v)
	}
	return append(out, old[:keep]...)
}
