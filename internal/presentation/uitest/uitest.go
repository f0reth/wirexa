// Package uitest は、synctest の中で画面を操作するテストの部品を提供する。
package uitest

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ウィンドウを最小にしたときの、画面を切り替えるバーを除いた大きさ。
const (
	SmallestWidth  = 752
	SmallestHeight = 600
)

// Tester は画面を操作し、見えるものを確かめる。操作できなければ、その場でテストを失敗にする。
type Tester struct {
	*ui.Tester
	T *testing.T
}

// New は、サイドバーと本体を並べた画面を作る。
func New(sidebar, main func()) *ui.Tester {
	fill := s.Of(s.Width(s.Fill), s.Height(s.Fill))
	return ui.NewTester(func() {
		ui.Row().Style(fill, s.Gap(12), s.Padding(12)).Children(func() {
			ui.Column().Style(s.Width(240), s.Height(s.Fill)).Children(sidebar)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(main)
		})
	}, 1000, 700)
}

// Run は、サイドバーと本体を並べた画面を synctest の中で作り、test に渡す。最後に、更新されない読み取りがないことを確かめる。
func Run(t *testing.T, build func(t *testing.T) (sidebar, main func(), test func(x *Tester))) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		sidebar, main, test := build(t)
		x := &Tester{T: t, Tester: New(sidebar, main)}
		x.Settle()
		test(x)
		if u := x.Untracked(); len(u) > 0 {
			t.Errorf("更新されない読み取り: %v", u)
		}
	})
}

// Settle は処理の結果を画面に出す。結果を受けて始まる処理もあるので、何度か繰り返す。
func (x *Tester) Settle() {
	for range 5 {
		synctest.Wait()
		x.Frame()
	}
	x.wantNames()
}

// wantNames は、キーボードで選べるもののすべてに、読み上げる名前があることを確かめる。
func (x *Tester) wantNames() {
	x.T.Helper()
	all := x.AccessAll()
	open := slices.ContainsFunc(all, func(a ui.AccessInfo) bool { return a.Expanded })
	for i := range all {
		a := &all[i]
		if a.Role == ui.RoleList && open {
			continue // 開いた選択欄の候補の一覧。MyGo が作るので、名前を付けられない。
		}
		if a.Focusable && a.Name == "" {
			x.T.Errorf("名前がない: role %v, value %q, placeholder %q, %+v", a.Role, a.Value, a.Placeholder, a.Bounds)
		}
	}
}

// Click は name のものを押す。
func (x *Tester) Click(name string) {
	x.T.Helper()
	if err := x.Tester.Click(name); err != nil {
		x.T.Fatalf("%v: %q", err, x.Texts())
	}
	x.Settle()
}

// Fill は欄の中身を text に置き換える。
func (x *Tester) Fill(name, text string) {
	x.T.Helper()
	x.Click(name) // 見出しを押しても、その欄に移る。
	x.Command("selectAll")
	x.Key(0, ui.KeyBackspace)
	x.Type(text)
	x.Settle()
}

// Choose は name の選択欄で option を選ぶ。
func (x *Tester) Choose(name, option string) {
	x.T.Helper()
	x.Click(name)
	x.Click(option)
	x.Advance(time.Second) // 閉じる動きを終わらせる
}

// Want は texts がどれも見えることを確かめる。
func (x *Tester) Want(texts ...string) {
	x.T.Helper()
	for _, text := range texts {
		if !x.HasText(text) {
			x.T.Errorf("%q が見えない: %q", text, x.Texts())
		}
	}
}

// WantNot は texts がどれも見えないことを確かめる。
func (x *Tester) WantNot(texts ...string) {
	x.T.Helper()
	for _, text := range texts {
		if x.HasText(text) {
			x.T.Errorf("%q が見える: %q", text, x.Texts())
		}
	}
}

// Has は name の要素があるかを返す。
func (x *Tester) Has(name string) bool {
	return slices.ContainsFunc(x.AccessAll(), func(a ui.AccessInfo) bool { return a.Name == name })
}

// Access は name の要素を返す。見出しの文字と入力欄の両方があれば、入力欄を選ぶ。
func (x *Tester) Access(name string) ui.AccessInfo {
	x.T.Helper()
	all := x.AccessAll()
	for i := range all {
		if all[i].Name == name && all[i].Focusable {
			return all[i]
		}
	}
	info, ok := x.AccessNamed(name)
	if !ok {
		x.T.Fatalf("%q がない: %q", name, x.Texts())
	}
	return info
}

// WantValue は name の欄の中身を確かめる。
func (x *Tester) WantValue(name, value string) {
	x.T.Helper()
	if got := x.Access(name).Value; got != value {
		x.T.Errorf("%s = %q, want %q", name, got, value)
	}
}

// WantDialog は name を含むダイアログが開いているかを確かめる。
func (x *Tester) WantDialog(name string, open bool) {
	x.T.Helper()
	x.Advance(time.Second) // 閉じる動きを終わらせる
	if got := x.Has(name); got != open {
		x.T.Errorf("%q のダイアログが開いている = %t", name, got)
	}
}
