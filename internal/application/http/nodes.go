package httpapp

import (
	"context"
	"uuid"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// Nodes は保存したフォルダーとリクエストを扱う。並びが変わる操作は、変えた後の一覧を返す。
type Nodes struct{ repo domain.NodeRepository }

// NewNodes は Nodes を生成する。
func NewNodes(repo domain.NodeRepository) *Nodes { return &Nodes{repo} }

// List は一覧を返す。
func (s *Nodes) List(ctx context.Context) ([]domain.Node, error) { return s.repo.List(ctx) }

// Add は親の末尾に加え、付けた ID を返す。req が nil ならフォルダーにする。
func (s *Nodes) Add(ctx context.Context, parentID, name string, req *domain.Request) (string, []domain.Node, error) {
	name, err := domain.NodeName(name)
	if err != nil {
		return "", nil, err
	}
	id := uuid.New().String()
	nodes, err := s.listAfter(ctx, s.repo.Add(ctx, id, parentID, name, req))
	return id, nodes, err
}

// Rename は名前を変える。
func (s *Nodes) Rename(ctx context.Context, id, name string) ([]domain.Node, error) {
	name, err := domain.NodeName(name)
	if err != nil {
		return nil, err
	}
	return s.listAfter(ctx, s.repo.Rename(ctx, id, name))
}

// Delete は、中にあるものも含めて消す。
func (s *Nodes) Delete(ctx context.Context, id string) ([]domain.Node, error) {
	return s.listAfter(ctx, s.repo.Delete(ctx, id))
}

// Move は parentID の中の、beforeID の前へ動かす。beforeID が空なら末尾へ動かす。
func (s *Nodes) Move(ctx context.Context, id, parentID, beforeID string) ([]domain.Node, error) {
	return s.listAfter(ctx, s.repo.Move(ctx, id, parentID, beforeID))
}

// UpdateRequest はリクエストの中身を書き換える。
func (s *Nodes) UpdateRequest(ctx context.Context, id string, req *domain.Request) ([]domain.Node, error) {
	return s.listAfter(ctx, s.repo.UpdateRequest(ctx, id, req))
}

// Request はリクエストの中身を返す。
func (s *Nodes) Request(ctx context.Context, id string) (domain.Request, error) {
	return s.repo.Request(ctx, id)
}

// SetExpanded はフォルダーの開閉を覚える。
func (s *Nodes) SetExpanded(ctx context.Context, id string, expanded bool) error {
	return s.repo.SetExpanded(ctx, id, expanded)
}

func (s *Nodes) listAfter(ctx context.Context, err error) ([]domain.Node, error) {
	if err != nil {
		return nil, err
	}
	return s.repo.List(ctx)
}
