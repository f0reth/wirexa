package store

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/f0reth/Wirexa/internal/domain"
	mqttdomain "github.com/f0reth/Wirexa/internal/domain/mqtt"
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

// 表ごとに、すべての項目が元のまま読み戻せる。項目ごとに違う値にして、列の取り違えも見つける。
func TestOrdered_RoundTrip(t *testing.T) {
	st := mustOpen(t, t.TempDir(), Opened)
	roundTrip(t, st.UDPTargets(), udpdomain.Target{ID: "1", Name: "2", Host: "3", Port: 4})
	roundTrip(t, st.MQTTProfiles(), mqttdomain.Profile{
		ID: "1", Name: "2", Scheme: "3", Host: "4", Port: 5, ClientID: "6", Username: "7", Password: "8", UseTLS: true,
	})
	roundTrip(t, st.MQTTPresets(), mqttdomain.Preset{ID: "1", Name: "2", Topic: "3", Payload: "4\n", QoS: 2, Retain: true})
}

func roundTrip[T comparable](t *testing.T, repo *Ordered[T], full T) {
	t.Helper()
	for i, v := 0, reflect.ValueOf(full); i < v.NumField(); i++ {
		if v.Field(i).IsZero() {
			t.Errorf("%T.%s を埋めていない", full, v.Type().Field(i).Name)
		}
	}
	// 列と項目の対応がずれていても読み書きの両方でずれるので、往復だけでは分からない。
	fields, item := repo.fields(&full), reflect.ValueOf(&full).Elem()
	if len(fields) != item.NumField() || len(repo.columns) != len(fields) {
		t.Fatalf("%T: 項目 %d、列 %d", full, item.NumField(), len(repo.columns))
	}
	for i, column := range repo.columns {
		name := strings.ReplaceAll(column, "_", "")
		field := item.FieldByNameFunc(func(s string) bool { return strings.EqualFold(s, name) })
		if !field.IsValid() || field.Addr().Interface() != fields[i] {
			t.Errorf("%T: 列 %s が別の項目に対応している", full, column)
		}
	}
	if err := repo.Add(t.Context(), full); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.List(t.Context()); err != nil || !slices.Equal(got, []T{full}) {
		t.Errorf("追加: %+v %v, want %+v", got, err, full)
	}
	empty := *new(T)
	*repo.fields(&empty)[0].(*string) = "1"
	for _, item := range []T{empty, full} {
		if err := repo.Update(t.Context(), item); err != nil {
			t.Fatal(err)
		}
		if got, err := repo.List(t.Context()); err != nil || !slices.Equal(got, []T{item}) {
			t.Errorf("変更: %+v %v, want %+v", got, err, item)
		}
	}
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
