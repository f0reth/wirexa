package main

import (
	"context"

	"github.com/egoist/mygo/plugins/sqlite"
)

// store は DB への変更を 1 つの goroutine で順に実行する。
type store struct {
	db   *sqlite.DB
	jobs chan func()
	done chan struct{}
}

func openStore(path string) (*store, error) {
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	if err != nil {
		return nil, err
	}
	if _, err := db.Execute(context.Background(), "CREATE TABLE IF NOT EXISTS draft (id INTEGER PRIMARY KEY, body TEXT NOT NULL) STRICT"); err != nil {
		return nil, err
	}
	st := &store{db: db, jobs: make(chan func(), 1024), done: make(chan struct{})}
	go func() {
		defer close(st.done)
		for job := range st.jobs {
			job()
		}
	}()
	return st, nil
}

// save は body の保存を順番待ちに入れる。待たずに戻る。report は保存用の goroutine で呼ばれるので、
// main スレッドを待ってはならない。待つと flush と互いに待ち合う。
func (st *store) save(body string, report func(error)) {
	st.jobs <- func() {
		_, err := st.db.Execute(context.Background(), "INSERT INTO draft (body) VALUES (?)", body)
		report(err)
	}
}

// flush は、ここまでに頼まれた保存が終わるのを待つ。
func (st *store) flush() {
	done := make(chan struct{})
	st.jobs <- func() { close(done) }
	<-done
}

func (st *store) close() error {
	close(st.jobs)
	<-st.done
	return st.db.Close()
}
