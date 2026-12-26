package httpdomain

import (
	"context"
	"strings"

	cmn "github.com/f0reth/Wirexa/internal/domain"
)

// Node は、保存したフォルダーかリクエスト。リクエストの中身は含まない。
type Node struct {
	ID string
	// ParentID は入れてあるフォルダー。最上位なら空。
	ParentID string
	Name     string
	Method   string // リクエストのメソッド。フォルダーなら空
	Folder   bool
	Expanded bool
}

// NodeName は、前後の空白を除いた名前を返す。何も残らなければエラーにする。
func NodeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", &cmn.ValidationError{Field: "name", Message: "is required"}
	}
	return name, nil
}

// NodeRepository は Node の保存先。見つからない ID には NotFoundError を返す。
type NodeRepository interface {
	// List は、同じ親の中では並び順に返す。
	List(ctx context.Context) ([]Node, error)
	// Add は親の末尾に加える。req が nil ならフォルダーにする。
	Add(ctx context.Context, id, parentID, name string, req *Request) error
	Rename(ctx context.Context, id, name string) error
	SetExpanded(ctx context.Context, id string, expanded bool) error
	// Delete は中にあるものも消す。
	Delete(ctx context.Context, id string) error
	// Move は parentID の中の、beforeID の前へ動かす。beforeID が空なら末尾へ動かす。
	Move(ctx context.Context, id, parentID, beforeID string) error
	Request(ctx context.Context, id string) (Request, error)
	UpdateRequest(ctx context.Context, id string, req *Request) error
}
