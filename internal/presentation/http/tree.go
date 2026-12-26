package httpui

import domain "github.com/f0reth/Wirexa/internal/domain/http"

// tree は、保存したフォルダーとリクエストの一覧。作った後は変えない。
type tree struct {
	byID map[string]domain.Node
	kids map[string][]domain.Node // 親の ID で引く。最上位は空
}

func newTree(nodes []domain.Node) *tree {
	t := &tree{byID: map[string]domain.Node{}, kids: map[string][]domain.Node{}}
	for i := range nodes {
		n := nodes[i]
		t.byID[n.ID] = n
		t.kids[n.ParentID] = append(t.kids[n.ParentID], n)
		if n.Folder && t.kids[n.ID] == nil {
			t.kids[n.ID] = []domain.Node{} // 空のフォルダーも開けるように、nil と区別する。
		}
	}
	return t
}

// visible は、画面に並ぶ順の ID を返す。閉じたフォルダーの中は含まない。
func (t *tree) visible(expanded func(id string) bool) []string {
	var out []string
	var walk func(parentID string)
	walk = func(parentID string) {
		kids := t.kids[parentID]
		for i := range kids {
			out = append(out, kids[i].ID)
			if expanded(kids[i].ID) {
				walk(kids[i].ID)
			}
		}
	}
	walk("")
	return out
}

// isRequest は、id のリクエストがあるかを返す。
func (t *tree) isRequest(id string) bool {
	n, ok := t.byID[id]
	return ok && !n.Folder
}
