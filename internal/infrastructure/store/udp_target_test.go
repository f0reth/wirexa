package store

import (
	"errors"
	"slices"
	"testing"

	"github.com/f0reth/Wirexa/internal/domain"
	udpdomain "github.com/f0reth/Wirexa/internal/domain/udp"
)

func wantNotFound(t *testing.T, err error, id string) {
	t.Helper()
	if e, ok := errors.AsType[*domain.NotFoundError](err); !ok || e.ID != id {
		t.Errorf("err = %v, want NotFoundError for %s", err, id)
	}
}

func TestUDPTargets(t *testing.T) {
	dir := t.TempDir()
	st := mustOpen(t, dir, Opened)
	repo := st.UDPTargets()
	want := func(targets ...udpdomain.Target) {
		t.Helper()
		if got, err := repo.List(t.Context()); err != nil || !slices.Equal(got, targets) {
			t.Errorf("List() = %+v %v, want %+v", got, err, targets)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	want()
	a := udpdomain.Target{ID: "a", Name: "名前 'A'", Host: "192.0.2.1", Port: 1}
	b := udpdomain.Target{ID: "b", Name: "B", Host: "example.com", Port: 65535}
	c := udpdomain.Target{ID: "c", Name: "", Host: "h", Port: 9}
	for _, target := range []udpdomain.Target{a, b, c} {
		must(repo.Add(t.Context(), target))
	}
	want(a, b, c)

	b.Name, b.Host, b.Port = "B2", "192.0.2.2", 2
	must(repo.Update(t.Context(), b))
	want(a, b, c)

	must(repo.Move(t.Context(), "c", "a"))
	want(c, a, b)

	// 途中を消して番号が飛んでも、新しいものは末尾に並ぶ。
	must(repo.Delete(t.Context(), "c"))
	must(repo.Delete(t.Context(), "a"))
	want(b)
	must(repo.Add(t.Context(), a))
	must(repo.Add(t.Context(), c))
	must(repo.Move(t.Context(), "c", "b"))
	want(c, b, a)

	wantNotFound(t, repo.Update(t.Context(), udpdomain.Target{ID: "x"}), "x")
	wantNotFound(t, repo.Delete(t.Context(), "x"), "x")
	wantNotFound(t, repo.Move(t.Context(), "x", ""), "x")
	wantNotFound(t, repo.Move(t.Context(), "c", "x"), "x")
	if repo.Add(t.Context(), b) == nil {
		t.Error("同じ ID を 2 つ保存できた")
	}
	want(c, b, a)

	// 並び順も含めて、次の起動に残る。
	must(st.Close())
	repo = mustOpen(t, dir, Opened).UDPTargets()
	want(c, b, a)
}

func TestMoveBefore(t *testing.T) {
	ids := []string{"a", "b", "c"}
	for _, tt := range []struct{ id, before, want string }{
		{"a", "", "bca"},
		{"a", "c", "bac"},
		{"c", "a", "cab"},
		{"c", "b", "acb"},
		{"a", "b", "abc"},
		{"c", "", "abc"},
		{"b", "b", "abc"},
	} {
		got, err := moveBefore(ids, tt.id, tt.before, "x")
		if err != nil || !slices.Equal(got, []string{tt.want[:1], tt.want[1:2], tt.want[2:]}) {
			t.Errorf("moveBefore(%s, %q) = %v %v, want %s", tt.id, tt.before, got, err, tt.want)
		}
	}
	if !slices.Equal(ids, []string{"a", "b", "c"}) {
		t.Errorf("元の並びを書き換えた: %v", ids)
	}
}
