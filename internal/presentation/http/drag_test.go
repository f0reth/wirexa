package httpui

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// at は行 name の、高さの割合 ratio の点を返す。
func (x *screenTest) at(name string, ratio float32) ui.Point {
	x.T.Helper()
	box, ok := x.Find(name)
	if !ok {
		x.T.Fatalf("%q が見えない: %q", name, x.Texts())
	}
	return ui.Point{X: box.X + 4, Y: box.Y + box.H/2 + rowHeight*(ratio-0.5)}
}

// startDrag は from を押して to まで動かし、離さずに戻る。
func (x *screenTest) startDrag(from, to ui.Point) {
	x.Press(from, 0)
	x.MoveTo(ui.Point{X: from.X + 10, Y: from.Y})
	x.MoveTo(to)
	x.Frame()
}

func dragNodes() *fakeNodes {
	return savedNodes("F1", "F1/r1", "F1/F2", "F1/F2/r2", "F1/r3", "F3", "r4")
}

func TestDrag(t *testing.T) {
	const start = "F1(r1 F2(r2) r3) F3() r4"
	for _, tt := range []struct {
		name, from, to string
		ratio          float32
		want           string
	}{
		{"フォルダーの中へ", "r4", "F3", 0.5, "F1(r1 F2(r2) r3) F3(r4)"},
		{"行の前へ", "r4", "r1", 0.1, "F1(r4 r1 F2(r2) r3) F3()"},
		{"行の後ろへ", "r4", "r1", 0.9, "F1(r1 r4 F2(r2) r3) F3()"},
		{"同じ親の後ろへ", "r1", "r3", 0.9, "F1(F2(r2) r3 r1) F3() r4"},
		{"同じ親の前へ", "r3", "r1", 0.1, "F1(r3 r1 F2(r2)) F3() r4"},
		{"深い階層から最上位へ", "r2", "F3", 0.1, "F1(r1 F2() r3) r2 F3() r4"},
		{"最上位の並べ替え", "F1", "r4", 0.9, "F3() r4 F1(r1 F2(r2) r3)"},
		{"開いたフォルダーの下端は最初の子の前", "r4", "F1", 0.9, "F1(r4 r1 F2(r2) r3) F3()"},
		{"フォルダーごと", "F2", "F3", 0.5, "F1(r1 r3) F3(F2(r2)) r4"},
		{"自分の中へは動かない", "F1", "F2", 0.5, start},
		{"自分の上に落としても変わらない", "r1", "r1", 0.9, start},
		{"自分の上端に落としても変わらない", "r3", "r3", 0.1, start},
		{"自分のすぐ前に落としても変わらない", "r3", "F2", 0.1, "F1(r1 r3 F2(r2)) F3() r4"},
		{"今の場所", "r1", "F2", 0.1, start},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runWith(t, dragNodes(), &fakeLast{}, func(x *screenTest) {
				x.Drag(x.at(tt.from, 0.5), x.at(tt.to, tt.ratio))
				x.Settle()
				x.wantTree(tt.want)
				if (x.nodes.moves == 0) != (tt.want == start) {
					t.Errorf("%d 回動かした", x.nodes.moves)
				}
				if got := x.sc.side.target.Peek(); got != (hover{}) {
					t.Errorf("落とした後も表示が残る: %v", got)
				}
			})
		})
	}
}

func TestDrag_BlankArea(t *testing.T) {
	runWith(t, dragNodes(), &fakeLast{}, func(x *screenTest) {
		x.Drag(x.at("r2", 0.5), ui.Point{X: 100, Y: 600})
		x.Settle()
		x.wantTree("F1(r1 F2() r3) F3() r4 r2")
	})
}

func TestDrag_ClosedFolder(t *testing.T) {
	nodes := dragNodes()
	nodes.nodes[0].Expanded = false
	runWith(t, nodes, &fakeLast{}, func(x *screenTest) {
		x.startDrag(x.at("r4", 0.5), x.at("F1", 0.5))
		x.MoveTo(x.at("F1", 0.1)) // 端へずれたら、待っても開かない。
		x.settleAfter(2 * expandDelay)
		if x.Has("r1") {
			t.Error("止まっていないのに開いた")
		}
		x.MoveTo(x.at("F1", 0.5))
		x.Frame()
		x.settleAfter(2 * expandDelay)
		if !x.Has("r1") {
			t.Error("止まっていても開かない")
		}
		x.CancelPress()
		x.Settle()

		// 止まらずに落としても、落としたものが見えるように開く。
		nodes.nodes[5].Expanded = false
		x.sc.side.expanded.Delete("F3")
		x.Settle()
		x.Drag(x.at("r4", 0.5), x.at("F3", 0.5))
		x.Settle()
		if !x.Has("r4") {
			t.Error("落としたものが見えない")
		}
	})
}

func TestDrag_Escape(t *testing.T) {
	runWith(t, dragNodes(), &fakeLast{}, func(x *screenTest) {
		to := x.at("F3", 0.5)
		x.startDrag(x.at("r4", 0.5), to)
		if got := x.sc.side.target.Peek(); got != (hover{"F3", zoneInto}) {
			t.Errorf("落とす場所の表示 %v", got)
		}
		x.MoveTo(x.at("r3", 0.5))
		x.MoveTo(x.at("F2", 0.1))
		if got := x.sc.side.target.Peek(); got != (hover{"F2", zoneBefore}) {
			t.Errorf("落とす場所の表示 %v", got)
		}
		x.Key(0, ui.KeyEscape)
		x.Release(to)
		x.Settle()
		x.wantTree("F1(r1 F2(r2) r3) F3() r4")
		if got := x.sc.side.target.Peek(); got != (hover{}) {
			t.Errorf("やめた後も表示が残る: %v", got)
		}
	})
}

// 動かせない場所には、落とせる印を出さない。
func TestDrag_IntoItself(t *testing.T) {
	runWith(t, dragNodes(), &fakeLast{}, func(x *screenTest) {
		x.startDrag(x.at("F1", 0.5), x.at("F2", 0.5))
		if got := x.sc.side.target.Peek(); got != (hover{}) {
			t.Errorf("印を出した: %v", got)
		}
		x.CancelPress()
		x.Settle()
	})
}

// 端で止まっている間は送り続け、元の行が見えなくなっても落とせる。
func TestDrag_ScrollsAtEdge(t *testing.T) {
	var paths []string
	for i := range 60 {
		paths = append(paths, "r"+strconv.Itoa(i))
	}
	runWith(t, savedNodes(paths...), &fakeLast{}, func(x *screenTest) {
		box := x.sc.side.area.Bounds()
		x.startDrag(x.at("r0", 0.5), ui.Point{X: 100, Y: box.Y + box.H - 10})
		for range 300 {
			x.Advance(16 * time.Millisecond)
		}
		if !x.Has("r59") {
			t.Fatalf("末尾まで送られない: %q", x.Texts())
		}
		to := x.at("r50", 0.1)
		x.MoveTo(to)
		x.Release(to)
		x.Settle()
		if i := x.nodes.index("r0"); x.nodes.nodes[i+1].ID != "r50" {
			t.Errorf("r0 は %d 番目", i)
		}
	})
}

// 開いているリクエストを動かしても、開いたまま編集と保存を続けられる。
func TestDrag_OpenRequest(t *testing.T) {
	runWith(t, dragNodes(), &fakeLast{id: "r4"}, func(x *screenTest) {
		x.Fill("URL", "http://edited")
		x.Drag(x.at("r4", 0.5), x.at("F3", 0.5))
		x.Settle()
		x.WantValue("URL", "http://edited")
		x.settleAfter(2 * saveDelay)
		if got := x.nodes.requests["r4"].URL; got != "http://edited" {
			t.Errorf("%q", got)
		}
		x.press("r1") // 動かした直後でも、1 回押せば選べる。
		x.WantValue("URL", "http://r1")
		x.nodes.err = errors.New("disk is full")
		x.Drag(x.at("r3", 0.5), x.at("F3", 0.5))
		x.Settle()
		x.Want("Failed to move", "disk is full")
		x.wantTree("F1(r1 F2(r2) r3) F3(r4)")
	})
}
