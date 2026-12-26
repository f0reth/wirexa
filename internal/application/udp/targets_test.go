package udpapp

import (
	"testing"

	domain "github.com/f0reth/Wirexa/internal/domain/udp"
	"github.com/f0reth/Wirexa/internal/infrastructure/store"
	"github.com/f0reth/Wirexa/internal/testutil"
)

func TestTargets(t *testing.T) {
	st, _, err := store.Open(t.Context(), t.TempDir(), testutil.NoopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	targets := NewTargets(st.UDPTargets())
	want := func(got []domain.Target, err error, names ...string) {
		t.Helper()
		if err != nil || len(got) != len(names) {
			t.Fatalf("got %+v %v, want %v", got, err, names)
		}
		for i, name := range names {
			if got[i].Name != name {
				t.Errorf("got %+v, want %v", got, names)
			}
		}
	}

	for _, tt := range []struct {
		field string
		in    domain.Target
	}{
		{"host", domain.Target{Name: "A", Port: 9}},
		{"port", domain.Target{Name: "A", Host: "h"}},
		{"port", domain.Target{Name: "A", Host: "h", Port: 65536}},
	} {
		_, saveErr := targets.Save(t.Context(), tt.in)
		wantInvalid(t, saveErr, tt.field)
	}
	list, err := targets.List(t.Context())
	want(list, err)

	list, err = targets.Save(t.Context(), domain.Target{Name: "A", Host: "h", Port: 9})
	want(list, err, "A")
	list, err = targets.Save(t.Context(), domain.Target{Name: "B", Host: "h", Port: 9})
	want(list, err, "A", "B")
	a, b := list[0], list[1]
	if a.ID == "" || a.ID == b.ID {
		t.Fatalf("ID が重なっている: %q %q", a.ID, b.ID)
	}

	a.Name = "A2"
	list, err = targets.Save(t.Context(), a)
	want(list, err, "A2", "B")
	list, err = targets.Move(t.Context(), a.ID, "")
	want(list, err, "B", "A2")
	list, err = targets.Delete(t.Context(), b.ID)
	want(list, err, "A2")

	// 消えた送信先を保存しても、作り直さない。
	if _, saveErr := targets.Save(t.Context(), b); saveErr == nil {
		t.Error("消えた送信先を保存できた")
	}
	list, err = targets.List(t.Context())
	want(list, err, "A2")
}
