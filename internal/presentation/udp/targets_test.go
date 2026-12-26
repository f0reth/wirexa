package udpui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/udp"
)

// fakeTargets は送信先をメモリに持つ。検証は本物と同じ規則で行う。
type fakeTargets struct {
	err   error
	block chan struct{}
	items []domain.Target
	moves []string
}

func (f *fakeTargets) result(err error) ([]domain.Target, error) {
	if f.block != nil {
		<-f.block
	}
	if failure := errors.Join(f.err, err); failure != nil {
		return nil, failure
	}
	return slices.Clone(f.items), nil
}

func (f *fakeTargets) List(context.Context) ([]domain.Target, error) { return f.result(nil) }

func (f *fakeTargets) Save(_ context.Context, t domain.Target) ([]domain.Target, error) {
	if err := errors.Join(f.err, t.Validate()); err != nil {
		return f.result(err)
	}
	if t.ID == "" {
		t.ID = fmt.Sprintf("new-%d", len(f.items))
		f.items = append(f.items, t)
	} else {
		f.items[slices.IndexFunc(f.items, func(o domain.Target) bool { return o.ID == t.ID })] = t
	}
	return f.result(nil)
}

func (f *fakeTargets) Delete(_ context.Context, id string) ([]domain.Target, error) {
	if f.err == nil {
		f.items = slices.DeleteFunc(f.items, func(o domain.Target) bool { return o.ID == id })
	}
	return f.result(nil)
}

func (f *fakeTargets) Move(_ context.Context, id, beforeID string) ([]domain.Target, error) {
	f.moves = append(f.moves, id+" before "+beforeID)
	return f.result(nil)
}

var (
	alpha = domain.Target{ID: "a", Name: "Alpha", Host: "127.0.0.1", Port: 9001}
	beta  = domain.Target{ID: "b", Name: "Beta", Host: "10.0.0.2", Port: 9002}
	gamma = domain.Target{ID: "c", Host: "10.0.0.3", Port: 9003} // 名前なし
)

func saved() *fakeTargets { return &fakeTargets{items: []domain.Target{alpha, beta, gamma}} }

func (x *screenTest) wantItems(want ...domain.Target) {
	x.t.Helper()
	if !slices.Equal(x.targets.items, want) {
		x.t.Errorf("保存 %+v\nwant %+v", x.targets.items, want)
	}
}

func (x *screenTest) wantDialog(name string, open bool) {
	x.t.Helper()
	x.Advance(time.Second) // 閉じる動きを終わらせる
	if _, ok := x.AccessNamed(name); ok != open {
		x.t.Errorf("%q のダイアログが開いている = %t", name, ok)
	}
}

func TestTargets_Create(t *testing.T) {
	run(t, func(x *screenTest) {
		x.want("No targets yet")
		x.click("New Target")
		x.fill("Name", "Device A")
		x.fill("Host", "192.168.0.10")
		x.fill("Port", "5000")
		x.click("Save")
		x.wantDialog("Save", false)
		x.want("Device A", "192.168.0.10:5000")
		x.wantNot("No targets yet")
		x.wantItems(domain.Target{ID: "new-0", Name: "Device A", Host: "192.168.0.10", Port: 5000})
	})
}

func TestTargets_InvalidInputKeepsDialog(t *testing.T) {
	run(t, func(x *screenTest) {
		x.click("New Target")
		x.fill("Name", "Bad")
		x.fill("Port", "9000")
		x.click("Save")
		x.want("Failed to save target", "invalid host: is required")
		x.fill("Host", "127.0.0.1")
		x.fill("Port", "0")
		x.click("Save")
		x.want("invalid port: must be 1-65535")
		x.wantDialog("Save", true)
		x.wantValue("Name", "Bad")
		x.wantItems()
		x.fill("Port", "1")
		x.Key(0, ui.KeyEnter) // 直して、Enter でも保存できる。
		x.settle()
		x.wantDialog("Save", false)
		x.want("127.0.0.1:1")
	})
}

func TestTargets_EditKeepsIDAndUpdatesForm(t *testing.T) {
	runWith(t, saved(), func(x *screenTest) {
		x.click("Alpha")
		x.click("Edit target Alpha")
		x.want("Edit Target")
		x.wantValue("Name", "Alpha")
		x.wantValue("Port", "9001")
		x.fill("Host", "10.0.0.5")
		x.fill("Port", "7000")
		x.click("Save")
		x.wantDialog("Save", false)
		x.want("10.0.0.5:7000")
		edited := domain.Target{ID: "a", Name: "Alpha", Host: "10.0.0.5", Port: 7000}
		x.wantItems(edited, beta, gamma)
		x.wantValue("Host", "10.0.0.5") // 選んである送信先なので、フォームも変わる。

		x.click("Edit target Beta")
		x.fill("Port", "1")
		x.click("Save")
		x.wantDialog("Save", false)
		x.wantValue("Port", "7000") // 選んでいない送信先では変わらない。
	})
}

// 保存を待つ間に閉じて開いた別のダイアログを、前の保存が閉じない。
func TestTargets_SaveFinishesAfterDialogClosed(t *testing.T) {
	runWith(t, saved(), func(x *screenTest) {
		x.targets.block = make(chan struct{})
		x.click("Edit target Alpha")
		x.click("Save")
		if !x.access("Save").Disabled {
			t.Error("保存中に押せる")
		}
		x.click("Cancel")
		x.Advance(time.Second)
		x.click("Edit target Beta")
		close(x.targets.block)
		x.settle()
		x.wantDialog("Save", true)
		x.wantValue("Name", "Beta")
	})
}

func TestTargets_Delete(t *testing.T) {
	runWith(t, saved(), func(x *screenTest) {
		x.click("Delete target Alpha")
		x.want("“Alpha” will be deleted")
		x.click("Cancel")
		x.wantDialog("Cancel", false)
		x.wantItems(alpha, beta, gamma)

		x.click("Delete target Alpha")
		x.click("Delete")
		x.wantDialog("Cancel", false)
		x.wantItems(beta, gamma)
		x.wantNot("127.0.0.1:9001")

		x.targets.err = errors.New("disk is full")
		x.click("Delete target Beta")
		x.click("Delete")
		x.want("Failed to delete target", "disk is full", "10.0.0.2:9002")
	})
}

func TestTargets_SelectFillsForm(t *testing.T) {
	runWith(t, saved(), func(x *screenTest) {
		x.click("Listen")
		x.click("Beta")
		x.wantValue("Host", "10.0.0.2") // 送信のタブに切り替わる。
		x.wantValue("Port", "9002")
		x.Key(0, ui.KeyDown)
		x.settle()
		x.wantValue("Host", "10.0.0.3")

		// 書き換えた後に同じ行を押すと、入れ直せる。
		x.fill("Host", "example")
		x.settle()
		x.wantValue("Host", "example")
		x.wantValue("Port", "9003")
		x.click("10.0.0.3:9003")
		x.wantValue("Host", "10.0.0.3")
	})
}

func TestTargets_Reorder(t *testing.T) {
	runWith(t, saved(), func(x *screenTest) {
		center := func(text string) ui.Rect {
			box, ok := x.Find(text)
			if !ok {
				t.Fatalf("%q がない", text)
			}
			return box
		}
		drag := func(from string, to ui.Point) {
			box := center(from)
			x.Drag(ui.Point{X: box.X + 5, Y: box.Y + box.H/2}, to)
			x.settle()
		}
		a, b, c := center("Alpha"), center("Beta"), center("10.0.0.3:9003")
		drag("Beta", ui.Point{X: a.X + 5, Y: a.Y - 4})
		drag("Alpha", ui.Point{X: c.X + 5, Y: c.Y + c.H + 100})
		drag("10.0.0.3:9003", ui.Point{X: b.X + 5, Y: b.Y - 4})
		if want := []string{"b before a", "a before ", "c before b"}; !reflect.DeepEqual(x.targets.moves, want) {
			t.Errorf("moves %q", x.targets.moves)
		}
	})
}

func TestTargets_LoadFailure(t *testing.T) {
	targets := saved()
	targets.err = errors.New("database is locked")
	runWith(t, targets, func(x *screenTest) {
		x.want("Failed to load targets", "database is locked", "No targets yet")
	})
}
