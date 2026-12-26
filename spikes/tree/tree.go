package main

import "slices"

// node はフォルダーかリクエスト。親が "" なら最上位に並ぶ。
type node struct {
	ID     string
	Parent string
	Name   string
	Folder bool
}

// forest は全ノードを、兄弟どうしが並び順になるように持つ。
type forest []node

func (f forest) children(parent string) []node {
	var out []node
	for _, n := range f {
		if n.Parent == parent {
			out = append(out, n)
		}
	}
	return out
}

func (f forest) find(id string) (node, bool) {
	i := slices.IndexFunc(f, func(n node) bool { return n.ID == id })
	if i < 0 {
		return node{}, false
	}
	return f[i], true
}

// contains は id が root 自身かその子孫かを返す。
func (f forest) contains(root, id string) bool {
	for id != "" {
		if id == root {
			return true
		}
		n, ok := f.find(id)
		if !ok {
			return false
		}
		id = n.Parent
	}
	return false
}

// place は挿入先。Parent の子のうち Before の前に入れる。Before が "" なら末尾。
type place struct {
	Parent string
	Before string
}

// allowed は id を p へ動かせるかを返す。リクエストの中と、自分や子孫の中へは動かせない。
func (f forest) allowed(id string, p place) bool {
	if _, ok := f.find(id); !ok {
		return false
	}
	if p.Parent == "" {
		return true
	}
	parent, ok := f.find(p.Parent)
	return ok && parent.Folder && !f.contains(id, p.Parent)
}

// move は id を p へ動かした新しい並びを返す。動かせなければ false。
func (f forest) move(id string, p place) (forest, bool) {
	if !f.allowed(id, p) {
		return f, false
	}
	if p.Before == id { // 自分の前 = 自分の次の兄弟の前。
		p.Before = f.next(id)
	}
	moved, _ := f.find(id)
	moved.Parent = p.Parent
	out := slices.DeleteFunc(slices.Clone(f), func(n node) bool { return n.ID == id })
	at := len(out)
	if i := slices.IndexFunc(out, func(n node) bool { return n.ID == p.Before }); i >= 0 {
		at = i
	}
	return slices.Insert(out, at, moved), true
}

// next は id の次の兄弟の ID を返す。なければ ""。
func (f forest) next(id string) string {
	n, ok := f.find(id)
	if !ok {
		return ""
	}
	siblings := f.children(n.Parent)
	i := slices.IndexFunc(siblings, func(s node) bool { return s.ID == id })
	if i+1 < len(siblings) {
		return siblings[i+1].ID
	}
	return ""
}

// zone は行のどこに落とすか。
type zone int

const (
	zoneBefore zone = iota
	zoneInto
	zoneAfter
)

// zoneAt は行の中の高さの割合 (0〜1) から落とす場所を決める。
// フォルダーは上下の 4 分の 1 を前後、真ん中を中とし、リクエストは半分ずつにする。
func zoneAt(folder bool, ratio float32) zone {
	switch {
	case folder && ratio >= 0.25 && ratio <= 0.75:
		return zoneInto
	case ratio < 0.5:
		return zoneBefore
	default:
		return zoneAfter
	}
}

// placeAt は行 id の z に落としたときの挿入先を返す。
// 開いているフォルダーの下端は、見た目どおり最初の子の前にする。
func (f forest) placeAt(id string, z zone, expanded bool) place {
	n, _ := f.find(id)
	kids := f.children(id)
	switch {
	case z == zoneBefore:
		return place{Parent: n.Parent, Before: id}
	case z == zoneInto:
		return place{Parent: id}
	case expanded && len(kids) > 0:
		return place{Parent: id, Before: kids[0].ID}
	default:
		return place{Parent: n.Parent, Before: f.next(id)}
	}
}
