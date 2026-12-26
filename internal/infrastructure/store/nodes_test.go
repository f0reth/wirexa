package store

import (
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// fullRequest は、すべての項目を違う値で埋めたリクエスト。
func fullRequest() domain.Request {
	return domain.Request{
		Method: "POST", URL: "http://a/?x=<1>&y", Doc: "# 説明\n",
		Headers: []domain.Pair{{Key: "h", Value: "1", Enabled: true}, {Key: "h", Value: "2"}},
		Params:  []domain.Pair{{Key: "p", Value: "3", Enabled: true}},
		Body: domain.Body{
			Type: domain.BodyForm, JSON: "{\r\n}", Text: "本文", File: `C:\データ\a.bin`,
			URLEncoded: []domain.Pair{{Key: "u", Value: "4", Enabled: true}},
			Form: []domain.FormRow{
				{Key: "f", Value: "5", File: "/tmp/ファイル", ContentType: "text/csv", Kind: domain.FormFile, Enabled: true},
				{Kind: domain.FormJSON},
			},
		},
		Auth: domain.Auth{Type: domain.AuthBearer, Username: "user", Password: "pass", Token: "token"},
		Settings: domain.Settings{
			ProxyMode: domain.ProxyCustom, ProxyURL: "http://p", TimeoutSec: 6, MaxResponseMB: 7, InsecureSkipVerify: true, DisableRedirects: true,
		},
	}
}

// 項目を足して fullRequest に入れ忘れると、保存されなくても気付けない。
func TestFullRequest_HasEveryField(t *testing.T) {
	var check func(path string, v reflect.Value)
	check = func(path string, v reflect.Value) {
		if v.IsZero() {
			t.Errorf("%s を埋めていない", path)
		}
		switch v.Kind() { //nolint:exhaustive // 中に項目を持つ種類だけを見る
		case reflect.Struct:
			for i := range v.NumField() {
				check(path+"."+v.Type().Field(i).Name, v.Field(i))
			}
		case reflect.Slice:
			check(path+"[0]", v.Index(0))
		}
	}
	check("Request", reflect.ValueOf(fullRequest()))
}

// 保存する形を変えると、前の版で保存したものを読めなくなる。変えたら schemaVersion を上げる。
const goldenRequest = `{"method":"POST","url":"http://a/?x=\u003c1\u003e\u0026y","doc":"# 説明\n","headers":[{"key":"h","value":"1","enabled":true},{"key":"h","value":"2","enabled":false}],"params":[{"key":"p","value":"3","enabled":true}],"body":{"type":"form-data","json":"{\r\n}","text":"本文","urlEncoded":[{"key":"u","value":"4","enabled":true}],"form":[{"key":"f","value":"5","file":"/tmp/ファイル","contentType":"text/csv","kind":"file","enabled":true},{"key":"","value":"","file":"","contentType":"","kind":"json","enabled":false}],"file":"C:\\データ\\a.bin"},"auth":{"type":"bearer","username":"user","password":"pass","token":"token"},"settings":{"proxyMode":"custom","proxyUrl":"http://p","timeoutSec":6,"maxResponseMb":7,"insecureSkipVerify":true,"disableRedirects":true}}`

func TestRequestJSON(t *testing.T) {
	want := fullRequest()
	text, err := encodeRequest(&want)
	if err != nil || text != goldenRequest {
		t.Errorf("%v\n%s", err, text)
	}
	if got, err := decodeRequest(goldenRequest); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%v\n%+v\nwant %+v", err, got, want)
	}
	if _, err := decodeRequest("{"); err == nil {
		t.Error("壊れた JSON を読めた")
	}
}

type nodeTest struct {
	*testing.T
	repo *Nodes
}

// newNodeTest は、名前の頭が F のものをフォルダーとして、"F1/a" の形で書いたツリーを作る。ID は名前と同じにする。
func newNodeTest(t *testing.T, paths ...string) *nodeTest {
	t.Helper()
	x := &nodeTest{t, mustOpen(t, t.TempDir(), Opened).HTTPNodes()}
	for _, path := range paths {
		parent, name := "", path
		if i := strings.LastIndex(path, "/"); i >= 0 {
			parent, name = path[strings.LastIndex(path[:i], "/")+1:i], path[i+1:]
		}
		r := domain.NewRequest()
		req := &r
		if name[0] == 'F' {
			req = nil
		}
		if err := x.repo.Add(t.Context(), name, parent, name, req); err != nil {
			t.Fatal(err)
		}
	}
	return x
}

// tree は、ツリーを "F1(a F2()) b" の形で返す。
func (x *nodeTest) tree() string {
	x.Helper()
	nodes, err := x.repo.List(x.Context())
	if err != nil {
		x.Fatal(err)
	}
	var children func(parent string) string
	children = func(parent string) string {
		var out []string
		for i := range nodes {
			if n := &nodes[i]; n.ParentID == parent {
				text := n.ID
				if n.Folder {
					text += "(" + children(n.ID) + ")"
				}
				out = append(out, text)
			}
		}
		return strings.Join(out, " ")
	}
	return children("")
}

func (x *nodeTest) want(tree string) {
	x.Helper()
	if got := x.tree(); got != tree {
		x.Errorf("%s, want %s", got, tree)
	}
}

func TestNodes_Move(t *testing.T) {
	const start = "F1(a b F2(c)) F3() d"
	for _, tt := range []struct{ name, id, parent, before, want string }{
		{"同じ親の前へ", "b", "F1", "a", "F1(b a F2(c)) F3() d"},
		{"同じ親の後ろへ", "a", "F1", "F2", "F1(b a F2(c)) F3() d"},
		{"同じ親の末尾へ", "a", "F1", "", "F1(b F2(c) a) F3() d"},
		{"自分の前", "b", "F1", "b", start},
		{"別の親の末尾へ", "a", "F2", "", "F1(b F2(c a)) F3() d"},
		{"別の親の途中へ", "a", "F2", "c", "F1(b F2(a c)) F3() d"},
		{"最上位へ出す", "c", "", "F3", "F1(a b F2()) c F3() d"},
		{"最上位の末尾へ出す", "a", "", "", "F1(b F2(c)) F3() d a"},
		{"最上位から入れる", "d", "F1", "b", "F1(a d b F2(c)) F3()"},
		{"中身ごと動かす", "F1", "F3", "", "F3(F1(a b F2(c))) d"},
		{"最上位の並べ替え", "d", "", "F1", "d F1(a b F2(c)) F3()"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x := newNodeTest(t, "F1", "F1/a", "F1/b", "F1/F2", "F1/F2/c", "F3", "d")
			x.want(start)
			if err := x.repo.Move(t.Context(), tt.id, tt.parent, tt.before); err != nil {
				t.Error(err)
			}
			x.want(tt.want)
		})
	}
}

// 拒否した移動は、何も変えない。
func TestNodes_MoveRejected(t *testing.T) {
	x := newNodeTest(t, "F1", "F1/a", "F1/F2", "F1/F2/F3", "d")
	for _, tt := range []struct {
		err                error
		id, parent, before string
	}{
		{err: errInsideItself, id: "F1", parent: "F1"},
		{err: errInsideItself, id: "F1", parent: "F2"},
		{err: errInsideItself, id: "F1", parent: "F3"},
		{err: errInsideRequest, id: "d", parent: "a"},
		{id: "x", parent: ""},
		{id: "d", parent: "x"},
		{id: "d", parent: "", before: "a"}, // a は別の親にいる。
		{id: "d", parent: "F1", before: "x"},
	} {
		err := x.repo.Move(t.Context(), tt.id, tt.parent, tt.before)
		if tt.err != nil && !errors.Is(err, tt.err) {
			t.Errorf("%+v: %v", tt, err)
		}
		if tt.err == nil {
			missing := tt.id
			if tt.id == "d" {
				missing = tt.before + strings.Repeat(tt.parent, 1-min(1, len(tt.before)))
			}
			wantNotFound(t, err, missing)
		}
		x.want("F1(a F2(F3())) d")
	}
}

func TestNodes_AddRenameDelete(t *testing.T) {
	x := newNodeTest(t, "F1", "F1/a", "F1/F2", "F1/F2/b", "c")
	r := domain.NewRequest()
	if err := x.repo.Add(t.Context(), "z", "a", "z", &r); !errors.Is(err, errInsideRequest) {
		t.Error(err)
	}
	wantNotFound(t, x.repo.Add(t.Context(), "z", "x", "z", &r), "x")
	if err := x.repo.Rename(t.Context(), "a", "名前"); err != nil {
		t.Error(err)
	}
	if err := x.repo.SetExpanded(t.Context(), "F1", true); err != nil {
		t.Error(err)
	}
	nodes, err := x.repo.List(t.Context())
	i := slices.IndexFunc(nodes, func(n domain.Node) bool { return n.ID == "a" })
	j := slices.IndexFunc(nodes, func(n domain.Node) bool { return n.ID == "F1" })
	if err != nil || nodes[i] != (domain.Node{ID: "a", ParentID: "F1", Name: "名前", Method: "GET"}) ||
		nodes[j] != (domain.Node{ID: "F1", Name: "F1", Folder: true, Expanded: true}) {
		t.Errorf("%+v %v", nodes, err)
	}
	if err = x.repo.Delete(t.Context(), "F1"); err != nil {
		t.Error(err)
	}
	x.want("c")
	_, err = x.repo.Request(t.Context(), "b") // 中にあったものも残らない。
	wantNotFound(t, err, "b")
	wantNotFound(t, x.repo.Rename(t.Context(), "x", "n"), "x")
	wantNotFound(t, x.repo.SetExpanded(t.Context(), "x", true), "x")
	wantNotFound(t, x.repo.Delete(t.Context(), "x"), "x")
}

func TestNodes_Request(t *testing.T) {
	dir := t.TempDir()
	st := mustOpen(t, dir, Opened)
	repo, want := st.HTTPNodes(), domain.NewRequest()
	if err := errors.Join(repo.Add(t.Context(), "f", "", "f", nil), repo.Add(t.Context(), "a", "f", "a", &want)); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.Request(t.Context(), "a"); err != nil || got.Method != http.MethodGet || got.Settings != want.Settings {
		t.Errorf("%+v %v", got, err)
	}
	want = fullRequest()
	if err := repo.UpdateRequest(t.Context(), "a", &want); err != nil {
		t.Fatal(err)
	}
	// フォルダーはリクエストとして読み書きできない。
	wantNotFound(t, repo.UpdateRequest(t.Context(), "f", &want), "f")
	_, err := repo.Request(t.Context(), "f")
	wantNotFound(t, err, "f")
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	repo = mustOpen(t, dir, Opened).HTTPNodes()
	if got, err := repo.Request(t.Context(), "a"); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("再起動の後: %+v %v", got, err)
	}
	if nodes, err := repo.List(t.Context()); err != nil || !slices.ContainsFunc(nodes, func(n domain.Node) bool { return n.Method == http.MethodPost }) {
		t.Errorf("%+v %v", nodes, err)
	}
}
