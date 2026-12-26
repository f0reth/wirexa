// Package serial は、頼まれた順に 1 つずつ処理する仕組みを提供する。
package serial

import (
	"sync"
	"time"
)

// Queue は渡された処理を 1 つの goroutine で順に実行する。ゼロ値で使える。
// 保存を main スレッドの外で行いながら、後の保存が先の保存に追い越されないようにする。
type Queue struct {
	jobs    []func()
	mu      sync.Mutex
	running bool
}

// Do は job を列に入れ、待たずに戻る。どの goroutine からでも呼べる。
// job は main スレッドを待ってはならない。Flush は main スレッドで呼ばれるので、互いに待ち合って固まる。
func (q *Queue) Do(job func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = append(q.jobs, job)
	if !q.running {
		q.running = true
		go q.run()
	}
}

func (q *Queue) run() {
	for {
		q.mu.Lock()
		if len(q.jobs) == 0 {
			q.running = false
			q.mu.Unlock()
			return
		}
		job := q.jobs[0]
		q.jobs = q.jobs[1:]
		q.mu.Unlock()
		job()
	}
}

// Flush は、ここまでに渡された処理が終わるのを待つ。timeout までに終わらなければ false を返す。
func (q *Queue) Flush(timeout time.Duration) bool {
	done := make(chan struct{})
	q.Do(func() { close(done) })
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}
