package httpui

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
	"github.com/f0reth/Wirexa/internal/presentation/uitest"
)

// fakeNodes はメモリに保存する。
type fakeNodes struct {
	err      error // どの変更も、これで失敗する
	listErr  error
	requests map[string]domain.Request
	hold     chan struct{} // nil でなければ、変更と Request はこれを待つ
	nodes    []domain.Node
	saves    int // UpdateRequest が成功した回数
	moves    int
	mu       sync.Mutex
}

// savedNodes は、"F1/a" の形で書いたツリーを作る。名前の頭が F のものはフォルダーで、開いておく。ID は名前と同じにする。
// リクエストの URL は "http://" に名前を付けたもの。
func savedNodes(paths ...string) *fakeNodes {
	f := &fakeNodes{requests: map[string]domain.Request{}}
	for _, path := range paths {
		parts := strings.Split(path, "/")
		n := domain.Node{ID: parts[len(parts)-1], Name: parts[len(parts)-1]}
		if len(parts) > 1 {
			n.ParentID = parts[len(parts)-2]
		}
		if n.Folder = n.ID[0] == 'F'; n.Folder {
			n.Expanded = true
		} else {
			r := domain.NewRequest()
			r.URL = "http://" + n.ID
			f.requests[n.ID], n.Method = r, r.Method
		}
		f.nodes = append(f.nodes, n)
	}
	return f
}

func (f *fakeNodes) index(id string) int {
	return slices.IndexFunc(f.nodes, func(n domain.Node) bool { return n.ID == id })
}

// after は、変更に失敗しなければ change を行い、変えた後の一覧を返す。
func (f *fakeNodes) after(change func()) ([]domain.Node, error) {
	if f.hold != nil {
		<-f.hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	change()
	return append([]domain.Node{}, f.nodes...), nil
}

func (f *fakeNodes) List(context.Context) ([]domain.Node, error) {
	return append([]domain.Node{}, f.nodes...), f.listErr
}

func (f *fakeNodes) Add(_ context.Context, parentID, name string, req *domain.Request) (string, []domain.Node, error) {
	id := "new" + strconv.Itoa(len(f.nodes))
	nodes, err := f.after(func() {
		n := domain.Node{ID: id, ParentID: parentID, Name: name, Folder: req == nil}
		if req != nil {
			if f.requests == nil {
				f.requests = map[string]domain.Request{}
			}
			n.Method, f.requests[id] = req.Method, *req
		}
		f.nodes = append(f.nodes, n)
	})
	return id, nodes, err
}

func (f *fakeNodes) Rename(_ context.Context, id, name string) ([]domain.Node, error) {
	return f.after(func() { f.nodes[f.index(id)].Name = name })
}

func (f *fakeNodes) Delete(_ context.Context, id string) ([]domain.Node, error) {
	return f.after(func() {
		gone := map[string]bool{id: true}
		f.nodes = slices.DeleteFunc(f.nodes, func(n domain.Node) bool { // 親は子より前にある。
			gone[n.ID] = gone[n.ID] || gone[n.ParentID]
			return gone[n.ID]
		})
	})
}

func (f *fakeNodes) Move(_ context.Context, id, parentID, beforeID string) ([]domain.Node, error) {
	return f.after(func() {
		i := f.index(id)
		n := f.nodes[i]
		n.ParentID = parentID
		f.nodes = slices.Delete(f.nodes, i, i+1)
		to := len(f.nodes)
		if beforeID != "" {
			to = f.index(beforeID)
		}
		f.nodes = slices.Insert(f.nodes, to, n)
		f.moves++
	})
}

func (f *fakeNodes) SetExpanded(_ context.Context, id string, expanded bool) error {
	_, err := f.after(func() { f.nodes[f.index(id)].Expanded = expanded })
	return err
}

func (f *fakeNodes) Request(_ context.Context, id string) (domain.Request, error) {
	if f.hold != nil {
		<-f.hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.requests[id]
	if !ok {
		return r, errors.New("not readable")
	}
	return r, nil
}

func (f *fakeNodes) UpdateRequest(_ context.Context, id string, req *domain.Request) ([]domain.Node, error) {
	if f.hold != nil {
		<-f.hold
	}
	if f.index(id) < 0 {
		return nil, errors.New("not found")
	}
	return f.after(func() {
		f.requests[id] = *req
		f.nodes[f.index(id)].Method = req.Method
		f.saves++
	})
}

type fakeLast struct {
	err error
	id  string
}

func (f *fakeLast) Load() (string, error) { return f.id, f.err }

func (f *fakeLast) Save(id string) error {
	f.id = id
	return nil
}

// outline は、保存してあるツリーを "F1(a F2()) b" の形で返す。
func (f *fakeNodes) outline(parent string) string {
	var out []string
	for i := range f.nodes {
		if n := &f.nodes[i]; n.ParentID == parent {
			text := cmp.Or(n.Name, n.ID)
			if n.Folder {
				text += "(" + f.outline(n.ID) + ")"
			}
			out = append(out, text)
		}
	}
	return strings.Join(out, " ")
}

func (x *screenTest) wantTree(want string) {
	x.T.Helper()
	if got := x.nodes.outline(""); got != want {
		x.T.Errorf("%s, want %s", got, want)
	}
}

// menu は name の行の右クリックのメニューで item を選ぶ。
func (x *screenTest) menu(name, item string) {
	x.T.Helper()
	if err := x.RightClick(name); err != nil {
		x.T.Fatal(err)
	}
	x.Settle()
	if err := x.ChooseMenuItem(item); err != nil {
		x.T.Fatalf("%v: %q", err, x.Menu())
	}
	x.settleAfter(time.Millisecond)
}

// settleAfter は d だけ時間を進める。
func (x *screenTest) settleAfter(d time.Duration) {
	x.Advance(d)
	x.Settle()
}

// typeName は、名前の入力を text で終える。
func (x *screenTest) typeName(text string) {
	x.Command("selectAll")
	x.Type(text)
	x.Key(0, ui.KeyEnter)
	x.Settle()
}

func (x *screenTest) press(name string) {
	x.T.Helper()
	x.Click(name)
	x.settleAfter(time.Millisecond)
}

func TestSidebar_Add(t *testing.T) {
	runScreen(t, func(x *screenTest) {
		x.Want("No requests yet")
		x.press("New Folder")
		x.typeName("API")
		x.WantNot("No requests yet")
		x.menu("API", "New Request") // 閉じたフォルダーに加えると、開いて見せる。
		x.typeName("一覧")
		x.menu("API", "New Folder")
		x.typeName("管理")
		x.press("New Request")
		x.typeName("最上位")
		x.wantTree("API(一覧 管理()) 最上位")
		x.Want("API", "一覧", "管理", "最上位")
		if got := x.nodes.nodes[x.nodes.index(x.sc.openID.Peek())].Name; got != "最上位" {
			t.Errorf("加えたリクエストを開いていない: %q", got)
		}
		x.nodes.err = errors.New("disk is full")
		x.press("New Folder")
		x.Want("Failed to add the folder", "disk is full")
		x.press("New Request")
		x.Want("Failed to add the request")
		x.wantTree("API(一覧 管理()) 最上位")
	})
}

func TestSidebar_Rename(t *testing.T) {
	runWith(t, savedNodes("F1", "F1/a", "b"), &fakeLast{}, func(x *screenTest) {
		x.menu("F1", "Rename")
		x.typeName("フォルダー")
		x.menu("a", "Rename")
		x.Command("selectAll")
		x.Type("別の名前")
		x.Click("URL") // 欄の外を押しても決まる。
		x.wantTree("フォルダー(別の名前) b")
		x.menu("b", "Rename")
		x.Command("selectAll")
		x.Type("やめる")
		x.Key(0, ui.KeyEscape)
		x.Settle()
		x.menu("b", "Rename")
		x.typeName(" ")
		x.Want("b")
		x.wantTree("フォルダー(別の名前) b")
		x.nodes.err = errors.New("disk is full")
		x.menu("b", "Rename")
		x.typeName("c")
		x.Want("Failed to rename", "disk is full")
		if !x.HasExactText("b") || x.HasExactText("c") {
			t.Errorf("元の名前に戻らない: %q", x.Texts())
		}
	})
}

func TestSidebar_Delete(t *testing.T) {
	runWith(t, savedNodes("F1", "F1/a", "b"), &fakeLast{}, func(x *screenTest) {
		x.press("a")
		x.WantValue("URL", "http://a")
		x.menu("F1", "Delete...")
		x.Want("“F1” and everything in it will be deleted.")
		x.Click("Cancel")
		x.WantDialog("Delete folder?", false)
		x.menu("F1", "Delete...")
		x.Key(0, ui.KeyEscape)
		x.WantDialog("Delete folder?", false)
		x.wantTree("F1(a) b")

		x.nodes.err = errors.New("disk is full")
		x.menu("F1", "Delete...")
		x.Click("Delete")
		x.Want("Failed to delete", "disk is full", "F1")
		x.WantDialog("Delete folder?", false)
		x.nodes.err = nil

		// 開いているリクエストが消えたら、保存しようとせずに何も開いていない状態に戻る。
		x.Fill("URL", "http://edited")
		x.menu("F1", "Delete...")
		x.Click("Delete")
		x.WantDialog("Delete folder?", false)
		x.settleAfter(10 * saveDelay)
		x.wantTree("b")
		x.WantValue("URL", "")
		x.WantNot("Save failed")
		if x.last.id != "" {
			t.Errorf("消えた %q を覚えている", x.last.id)
		}
		x.menu("b", "Delete...")
		x.Want("“b” will be deleted.")
	})
}

func TestSidebar_Expanded(t *testing.T) {
	nodes := savedNodes("F1", "F1/a", "F2", "F2/b")
	nodes.nodes[2].Expanded = false
	runWith(t, nodes, &fakeLast{}, func(x *screenTest) {
		x.Want("a")
		if x.Has("b") {
			t.Error("閉じたフォルダーの中が見える")
		}
		x.press("F2")
		x.Key(0, ui.KeyRight)
		x.Settle()
		x.press("F1")
		x.Key(0, ui.KeyLeft)
		x.Settle()
		if x.Has("a") || !x.Has("b") {
			t.Errorf("開閉が変わらない: %q", x.Texts())
		}
		if nodes.nodes[0].Expanded || !nodes.nodes[2].Expanded {
			t.Errorf("開閉を保存していない: %+v", nodes.nodes)
		}
		x.Key(0, ui.KeyRight)
		x.Settle()
		if !nodes.nodes[0].Expanded {
			t.Error("2 回目の変更を保存していない")
		}
	})
}

func TestSidebar_LoadFails(t *testing.T) {
	nodes := savedNodes("a")
	nodes.listErr = errors.New("locked")
	runWith(t, nodes, &fakeLast{id: "a"}, func(x *screenTest) {
		x.Want("Failed to load the requests", "locked")
		x.WantValue("URL", "")
	})
}

func TestOpen_SwitchAndRestore(t *testing.T) {
	last := &fakeLast{id: "b"}
	runWith(t, savedNodes("F1", "F1/a", "b"), last, func(x *screenTest) {
		x.WantValue("URL", "http://b") // 前回のものを開く。
		x.settleAfter(10 * saveDelay)
		if x.nodes.saves != 0 {
			t.Errorf("開いただけで %d 回保存した", x.nodes.saves)
		}
		x.Fill("URL", "http://b/edited")
		x.press("a") // 自動保存を待たずに切り替える。
		x.WantValue("URL", "http://a")
		if x.nodes.requests["b"].URL != "http://b/edited" || last.id != "a" {
			t.Errorf("b = %q, last = %q", x.nodes.requests["b"].URL, last.id)
		}
		x.press("F1") // フォルダーを選んでも、開いているものは変わらない。
		x.WantValue("URL", "http://a")
		x.press("b")
		x.WantValue("URL", "http://b/edited")
	})
}

// キーボードだけで、フォルダーを開いて中のリクエストを開ける。
func TestOpen_ByKeyboard(t *testing.T) {
	nodes := savedNodes("F1", "F1/a", "b")
	nodes.nodes[0].Expanded = false
	runWith(t, nodes, &fakeLast{}, func(x *screenTest) {
		if err := x.Focus("Saved requests"); err != nil {
			t.Fatal(err)
		}
		for _, key := range []ui.Key{ui.KeyHome, ui.KeyRight, ui.KeyDown} {
			x.Key(0, key)
			x.Settle()
		}
		x.WantValue("URL", "http://a")
	})
}

func TestOpen_IgnoresMissingLast(t *testing.T) {
	for _, id := range []string{"x", "F1"} {
		runWith(t, savedNodes("F1", "a"), &fakeLast{id: id}, func(x *screenTest) {
			x.WantValue("URL", "")
			x.press("a")
			x.WantValue("URL", "http://a")
		})
	}
	runWith(t, savedNodes("a"), &fakeLast{id: "a", err: errors.New("locked")}, func(x *screenTest) {
		x.Want("Failed to restore the last request")
		x.WantValue("URL", "")
	})
}

func TestAutosave(t *testing.T) {
	runWith(t, savedNodes("a"), &fakeLast{id: "a"}, func(x *screenTest) {
		x.Fill("URL", "http://1")
		x.settleAfter(saveDelay / 4) // 画面を描くたびに、時計は少し進む。
		x.Click("URL")
		x.Type("2")
		x.Settle()
		x.settleAfter(saveDelay / 4)
		if x.nodes.saves != 0 {
			t.Error("編集の途中で保存した")
		}
		x.settleAfter(saveDelay)
		if x.nodes.saves != 1 || x.nodes.requests["a"].URL != "http://12" {
			t.Errorf("%d 回、%q", x.nodes.saves, x.nodes.requests["a"].URL)
		}
		// 保存したメソッドは一覧にも出る。
		x.Choose("Method", "DELETE")
		x.settleAfter(saveDelay)
		if got := x.sc.side.tree.Peek().byID["a"].Method; got != "DELETE" {
			t.Errorf("一覧のメソッド %q", got)
		}

		// 変換中は待つ。
		x.Click("Doc")
		x.Click("Notes")
		n := x.nodes.saves
		x.Compose("メモ", 2)
		x.settleAfter(10 * saveDelay)
		if x.nodes.saves != n {
			t.Error("変換中に保存した")
		}
		x.Type("メモ")
		x.settleAfter(saveDelay)
		if x.nodes.saves != n+1 || x.nodes.requests["a"].Doc != "メモ" {
			t.Errorf("%d 回、%q", x.nodes.saves-n, x.nodes.requests["a"].Doc)
		}
		// 終了するときは、変換中でも見えているとおりに保存する。
		x.Compose("も", 1)
		x.sc.Save()
		x.Settle()
		if got := x.nodes.requests["a"].Doc; got != "メモも" {
			t.Errorf("%q", got)
		}
	})
}

// 開いていない下書きは、どこにも保存しない。
func TestAutosave_NothingOpen(t *testing.T) {
	runWith(t, savedNodes("a"), &fakeLast{}, func(x *screenTest) {
		x.Fill("URL", "http://scratch")
		x.settleAfter(10 * saveDelay)
		x.sc.Save()
		x.Settle()
		if x.nodes.saves != 0 {
			t.Error("保存した")
		}
	})
}

func TestSaveFails(t *testing.T) {
	runWith(t, savedNodes("a", "b"), &fakeLast{id: "a"}, func(x *screenTest) {
		x.nodes.err = errors.New("disk is full")
		x.Fill("URL", "http://edited")
		x.settleAfter(saveDelay)
		x.Want("Save failed: disk is full")
		// 保存できない間は、入力を失わないように切り替えない。
		x.press("b")
		x.WantValue("URL", "http://edited")
		x.Want("Save failed: disk is full")
		if got := x.sc.side.selected.Peek(); got != "a" {
			t.Errorf("%q を選んでいる", got)
		}
		x.nodes.err = nil
		x.Click("Save again")
		x.WantNot("Save failed")
		if got := x.nodes.requests["a"].URL; got != "http://edited" {
			t.Errorf("%q", got)
		}
		x.press("b")
		x.WantValue("URL", "http://b")
	})
}

func TestOpen_Fails(t *testing.T) {
	nodes := savedNodes("a", "b")
	delete(nodes.requests, "b")
	runWith(t, nodes, &fakeLast{id: "a"}, func(x *screenTest) {
		x.press("b")
		x.Want("Failed to open the request", "not readable")
		x.WantValue("URL", "http://a")
		if got := x.sc.side.selected.Peek(); got != "a" {
			t.Errorf("%q を選んでいる", got)
		}
	})
}

// 開くのを待っている間の編集も失わず、最後に選んだものを開く。
func TestOpen_WhileWaiting(t *testing.T) {
	nodes := savedNodes("a", "b", "c")
	runWith(t, nodes, &fakeLast{id: "a"}, func(x *screenTest) {
		nodes.hold = make(chan struct{})
		x.press("b")
		x.press("c")
		x.Fill("URL", "http://late")
		close(nodes.hold)
		x.Settle()
		x.Settle()
		x.WantValue("URL", "http://c")
		if got := nodes.requests["a"].URL; got != "http://late" {
			t.Errorf("待っている間の編集を失った: %q", got)
		}
		if nodes.requests["b"].URL != "http://b" || nodes.requests["c"].URL != "http://c" {
			t.Errorf("別のリクエストを書き換えた: %+v", nodes.requests)
		}
	})
}

// 消すのを待っている間に別のものを選んでも、それが開く。消えたものの保存の失敗は知らせない。
func TestOpen_WhileDeleting(t *testing.T) {
	nodes := savedNodes("a", "b")
	runWith(t, nodes, &fakeLast{id: "a"}, func(x *screenTest) {
		nodes.hold = make(chan struct{})
		x.menu("a", "Delete...")
		x.Click("Delete")
		x.WantDialog("Delete request?", false)
		x.Fill("URL", "http://late")
		x.settleAfter(2 * saveDelay)
		x.press("b")
		close(nodes.hold)
		x.Settle()
		x.WantValue("URL", "http://b")
		x.WantNot("Save failed", "Failed to")
	})
}

// 消した後に終わった保存の失敗は、もう関係がないので知らせない。
func TestSave_AfterDelete(t *testing.T) {
	nodes := savedNodes("a")
	runWith(t, nodes, &fakeLast{id: "a"}, func(x *screenTest) {
		nodes.hold = make(chan struct{})
		x.menu("a", "Delete...")
		x.Click("Delete")
		x.WantDialog("Delete request?", false)
		x.Fill("URL", "http://late")
		x.settleAfter(2 * saveDelay)
		close(nodes.hold)
		x.Settle()
		x.WantValue("URL", "")
		x.WantNot("Save failed")
	})
}

func TestSidebar_EmptyFolder(t *testing.T) {
	if newTree([]domain.Node{{ID: "F", Folder: true}, {ID: "a"}}).kids["F"] == nil {
		t.Error("空のフォルダーを開けない")
	}
}

// 送信の途中で別のリクエストへ移ったら、応答は見せずに捨てる。
func TestOpen_WhileSending(t *testing.T) {
	runWith(t, savedNodes("a", "b"), &fakeLast{id: "a"}, func(x *screenTest) {
		x.Click("Send")
		x.press("b")
		x.Want("Send a request to see the response")
		if x.sender.ctxs[0].Err() == nil {
			t.Error("送信を取り消していない")
		}
		late := &stored{}
		x.answer(reply{res: domain.Response{Status: "200 late", Stored: late}})
		x.WantNot("late")
		if late.discarded != 1 {
			t.Errorf("%d 回捨てた", late.discarded)
		}
	})
}

// 別のリクエストの自動保存で一覧が変わっても、名前の入力は続けられる。
func TestSidebar_RenameSurvivesAutosave(t *testing.T) {
	runWith(t, savedNodes("F1", "a"), &fakeLast{id: "a"}, func(x *screenTest) {
		x.Choose("Method", "POST")
		x.menu("F1", "Rename")
		x.Command("selectAll")
		x.Type("途中")
		x.settleAfter(saveDelay)
		x.Want("POST")
		x.Type("まで")
		x.Key(0, ui.KeyEnter)
		x.Settle()
		x.wantTree("途中まで() a")
	})
}

// 見えていない所に加えても、そこまで送って名前を入力させる。
func TestSidebar_AddOutOfView(t *testing.T) {
	var paths []string
	for i := range 100 {
		paths = append(paths, "r"+strconv.Itoa(i))
	}
	runWith(t, savedNodes(paths...), &fakeLast{}, func(x *screenTest) {
		x.press("New Request")
		x.typeName("last")
		if got := x.nodes.nodes[100].Name; got != "last" {
			t.Errorf("%q", got)
		}
		x.Want("last")
	})
	runWith(t, savedNodes(paths...), &fakeLast{id: "r90"}, func(x *screenTest) {
		if !x.Has("r90") {
			t.Error("前回のリクエストまで送っていない")
		}
	})
}

// 最も小さいウィンドウでも、すべての操作に手が届く。
func TestSidebar_FitsSmallestWindow(t *testing.T) {
	runWith(t, savedNodes("F1", "F1/a very long name that does not fit in the sidebar at all"), &fakeLast{}, func(x *screenTest) {
		x.Resize(uitest.SmallestWidth, uitest.SmallestHeight)
		x.Settle()
		x.menu("a very long name that does not fit in the sidebar at all", "Rename")
		x.typeName("short")
		x.press("New Folder")
		x.typeName("F2")
		x.press("New Request")
		x.typeName("r")
		x.wantTree("F1(short) F2() r")
	})
}
