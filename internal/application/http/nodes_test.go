package httpapp

import (
	"context"
	"errors"
	"testing"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// fakeNodes は、受け取った名前と ID を記録する保存先。
type fakeNodes struct {
	domain.NodeRepository
	err   error
	nodes []domain.Node
}

func (f *fakeNodes) List(context.Context) ([]domain.Node, error) { return f.nodes, nil }

func (f *fakeNodes) Add(_ context.Context, id, parentID, name string, req *domain.Request) error {
	f.nodes = append(f.nodes, domain.Node{ID: id, ParentID: parentID, Name: name, Folder: req == nil})
	return f.err
}

func (f *fakeNodes) Rename(_ context.Context, _, name string) error {
	f.nodes[0].Name = name
	return f.err
}

func TestNodes(t *testing.T) {
	repo := &fakeNodes{}
	s := NewNodes(repo)
	id, nodes, err := s.Add(t.Context(), "p", " 名前 ", nil)
	if err != nil || id == "" || len(nodes) != 1 || nodes[0] != (domain.Node{ID: id, ParentID: "p", Name: "名前", Folder: true}) {
		t.Errorf("%q %+v %v", id, nodes, err)
	}
	if nodes, err = s.Rename(t.Context(), id, "\tb "); err != nil || nodes[0].Name != "b" {
		t.Errorf("%+v %v", nodes, err)
	}
	_, _, err = s.Add(t.Context(), "", " ", nil)
	_, renameErr := s.Rename(t.Context(), id, "")
	for _, err := range []error{err, renameErr} {
		if _, ok := errors.AsType[*cmn.ValidationError](err); !ok {
			t.Errorf("空の名前: %v", err)
		}
	}
	repo.err = errors.New("disk is full")
	if nodes, err = s.Rename(t.Context(), id, "c"); !errors.Is(err, repo.err) || nodes != nil {
		t.Errorf("%+v %v", nodes, err)
	}
}
