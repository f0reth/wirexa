// Package async は、main スレッドの外の処理と画面をつなぐ。
package async

import "github.com/egoist/mygo/ui"

// Runner は処理を main スレッドの外で実行する。順に行う保存には serial.Queue を、並べて行ってよい処理には Go を使う。
type Runner interface {
	Do(job func())
}

// Go は処理ごとに goroutine を作る Runner。
type Go struct{}

// Do は job を新しい goroutine で実行する。
func (Go) Do(job func()) { go job() }

// Run は work を r で実行し、結果を main スレッドで done に渡す。
// ウィンドウが閉じた後に終わった work の結果は捨てられる。
func Run[T any](c *ui.Context, r Runner, work func() (T, error), done func(T, error)) {
	r.Do(func() {
		v, err := work()
		c.Post(func() { done(v, err) })
	})
}
