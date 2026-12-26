package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func small() forest { return sample()[:7] }

// outline は木を "f1(r1 f2(r2) r3) f3() r4" の形にする。
func outline(f forest, parent string) string {
	var parts []string
	for _, n := range f.children(parent) {
		if n.Folder {
			parts = append(parts, n.ID+"("+outline(f, n.ID)+")")
		} else {
			parts = append(parts, n.ID)
		}
	}
	return strings.Join(parts, " ")
}

// at は行 name の、高さの割合 ratio の点を返す。
func at(t *testing.T, tt *ui.Tester, name string, ratio float32) ui.Point {
	t.Helper()
	box, ok := tt.Find(name)
	if !ok {
		t.Fatalf("%q が見えない: %q", name, tt.Texts())
	}
	top := box.Y + box.H/2 - rowHeight/2
	return ui.Point{X: box.X + 4, Y: top + rowHeight*ratio}
}

func TestDragAndDrop(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		ratio          float32
		want           string
	}{
		{"フォルダーの中へ", "最上位のリクエスト", "空のフォルダー", 0.5, "f1(r1 f2(r2) r3) f3(r4)"},
		{"行の前へ", "最上位のリクエスト", "一覧", 0.1, "f1(r4 r1 f2(r2) r3) f3()"},
		{"行の後ろへ", "最上位のリクエスト", "一覧", 0.9, "f1(r1 r4 f2(r2) r3) f3()"},
		{"同じ親の後ろへ", "一覧", "作成", 0.9, "f1(f2(r2) r3 r1) f3() r4"},
		{"同じ親の前へ", "作成", "一覧", 0.1, "f1(r3 r1 f2(r2)) f3() r4"},
		{"深い階層から最上位へ", "削除", "空のフォルダー", 0.1, "f1(r1 f2() r3) r2 f3() r4"},
		{"開いたフォルダーの下端は最初の子の前", "最上位のリクエスト", "ユーザー API", 0.9, "f1(r4 r1 f2(r2) r3) f3()"},
		{"フォルダーごと", "管理", "空のフォルダー", 0.5, "f1(r1 r3) f3(f2(r2)) r4"},
		{"自分の子孫へは動かない", "ユーザー API", "管理", 0.5, "f1(r1 f2(r2) r3) f3() r4"},
		{"自分の上に落としても変わらない", "一覧", "一覧", 0.9, "f1(r1 f2(r2) r3) f3() r4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp(small())
			tt := ui.NewTester(a.view, 640, 720)
			tt.Drag(at(t, tt, tc.from, 0.5), at(t, tt, tc.to, tc.ratio))
			tt.Frame()
			if got := outline(a.nodes.Peek(), ""); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
			if a.target.Peek() != (hover{}) {
				t.Errorf("落とした後も表示が残る: %v", a.target.Peek())
			}
		})
	}
}

func TestDropOnBlankAreaMovesToRootEnd(t *testing.T) {
	a := newApp(small())
	tt := ui.NewTester(a.view, 640, 720)
	tt.Drag(at(t, tt, "削除", 0.5), ui.Point{X: 300, Y: 600})
	tt.Frame()
	if got, want := outline(a.nodes.Peek(), ""), "f1(r1 f2() r3) f3() r4 r2"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// startDrag は from を押して to まで動かし、離さずに返す。
func startDrag(tt *ui.Tester, from, to ui.Point) {
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 10, Y: from.Y})
	tt.MoveTo(to)
	tt.Frame()
}

func TestHoverOpensClosedFolder(t *testing.T) {
	a := newApp(small())
	a.open.Delete("f1")
	tt := ui.NewTester(a.view, 640, 720)
	startDrag(tt, at(t, tt, "最上位のリクエスト", 0.5), at(t, tt, "ユーザー API", 0.5))
	if a.open.Has("f1") {
		t.Fatal("すぐに開いた")
	}
	tt.Advance(expandDelay + 50*time.Millisecond)
	if !a.open.Has("f1") {
		t.Error("止まっていても開かない")
	}
}

func TestEscapeCancels(t *testing.T) {
	a := newApp(small())
	tt := ui.NewTester(a.view, 640, 720)
	to := at(t, tt, "空のフォルダー", 0.5)
	startDrag(tt, at(t, tt, "最上位のリクエスト", 0.5), to)
	if a.target.Peek() != (hover{id: "f3", z: zoneInto}) {
		t.Fatalf("落とす場所の表示 %v", a.target.Peek())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(to)
	tt.Frame()
	if got, want := outline(a.nodes.Peek(), ""), outline(small(), ""); got != want {
		t.Errorf("取り消したのに動いた: %s", got)
	}
	if a.target.Peek() != (hover{}) {
		t.Errorf("取り消した後も表示が残る: %v", a.target.Peek())
	}
}

// 端で止まっている間スクロールし続け、元の行が画面から消えても落とせる。
func TestEdgeScrollsAndDrops(t *testing.T) {
	a := newApp(sample())
	tt := ui.NewTester(a.view, 640, 400)
	box := a.list.Bounds()
	edge := ui.Point{X: 100, Y: box.Y + box.H - 10}
	startDrag(tt, at(t, tt, "一覧", 0.5), edge)
	for range 300 {
		tt.Advance(scrollEvery)
	}
	if !tt.HasText("リクエスト 39") {
		t.Fatalf("末尾まで送られない: %q", tt.Texts())
	}
	to := at(t, tt, "リクエスト 35", 0.1)
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	if n, _ := a.nodes.Peek().find("r1"); n.Parent != "" || a.nodes.Peek().next("r1") != "x35" {
		t.Errorf("r1 = %+v, 次は %q", n, a.nodes.Peek().next("r1"))
	}
}

func TestLargeTree(t *testing.T) {
	var f forest
	for i := range 200 {
		id := fmt.Sprintf("d%d", i)
		f = append(f, node{ID: id, Name: id, Folder: true})
		for j := range 10 {
			f = append(f, node{ID: fmt.Sprintf("%s-%d", id, j), Parent: id, Name: fmt.Sprintf("%s-%d", id, j)})
		}
	}
	a := newApp(f)
	for i := range 200 {
		a.open.Add(fmt.Sprintf("d%d", i))
	}
	start := time.Now()
	tt := ui.NewTester(a.view, 640, 720)
	t.Logf("2,200 行を開く %v", time.Since(start))
	start = time.Now()
	tt.Drag(at(t, tt, "d0-0", 0.5), at(t, tt, "d1", 0.5))
	tt.Frame()
	t.Logf("移動と描き直し %v", time.Since(start))
	if n, _ := a.nodes.Peek().find("d0-0"); n.Parent != "d1" {
		t.Errorf("移動していない: %+v", n)
	}
}
