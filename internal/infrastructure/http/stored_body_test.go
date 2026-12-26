package httpinfra

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

func newStore(t *testing.T) *bodyStore {
	t.Helper()
	s := newBodyStore(t.TempDir())
	t.Cleanup(s.close)
	return s
}

func mustStore(t *testing.T, s *bodyStore, text string) *storedBody {
	t.Helper()
	b, _, err := s.store(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func files(t *testing.T, s *bodyStore) int {
	t.Helper()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func TestStoredBody_SaveAndDiscard(t *testing.T) {
	s := newStore(t)
	b := mustStore(t, s, "full")
	dir := t.TempDir()
	dst := filepath.Join(dir, "out")
	if err := os.WriteFile(dst, []byte("a longer old file"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 { // 何度でも保存でき、前からあるファイルは置き換える。
		if err := b.SaveTo(dst); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.ReadFile(dst); string(got) != "full" {
		t.Errorf("保存した内容 %q", got)
	}

	// 保存できなくても、作りかけを残さず、もう一度保存できる。
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{filepath.Join(dir, "sub"), filepath.Join(dir, "missing", "out")} {
		if b.SaveTo(bad) == nil {
			t.Errorf("%s に保存できた", bad)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("作りかけが残った: %v", entries)
	}
	if err := b.SaveTo(dst); err != nil {
		t.Error(err)
	}

	b.Discard()
	b.Discard()
	if files(t, s) != 0 || len(s.bodies) != 0 {
		t.Error("破棄しても残った")
	}
	if err := b.SaveTo(dst); !errors.Is(err, domain.ErrResponseDiscarded) {
		t.Errorf("破棄した後の保存: %v", err)
	}
}

// 保存の途中で破棄しても、保存は最後まで終わり、その後に消える。
func TestStoredBody_DiscardWhileSaving(t *testing.T) {
	s := newStore(t)
	for range 20 {
		b := mustStore(t, s, strings.Repeat("x", 1<<20))
		dir := t.TempDir()
		var wg sync.WaitGroup
		for _, name := range []string{"a", "b"} {
			wg.Go(func() {
				path := filepath.Join(dir, name)
				err := b.SaveTo(path)
				if errors.Is(err, domain.ErrResponseDiscarded) {
					return
				}
				if info, statErr := os.Stat(path); err != nil || statErr != nil || info.Size() != 1<<20 {
					t.Errorf("保存が途中で終わった: %v, %v", err, statErr)
				}
			})
		}
		wg.Go(b.Discard)
		wg.Wait()
		if files(t, s) != 0 {
			t.Fatal("破棄しても残った")
		}
	}
}

// 保存の途中で 2 度破棄しても、保存が終わるまで消さない。
func TestStoredBody_DiscardTwice(t *testing.T) {
	s := newStore(t)
	b := mustStore(t, s, "x")
	b.refs++ // 保存の途中。
	b.Discard()
	b.Discard()
	if files(t, s) != 1 {
		t.Error("保存の途中で消した")
	}
	b.release()
	if files(t, s) != 0 {
		t.Error("保存が終わっても残った")
	}
}

func TestBodyStore_Limits(t *testing.T) {
	s := newStore(t)
	s.limit = 4
	bodies := make([]*storedBody, maxStoredFiles)
	for i := range bodies {
		bodies[i] = mustStore(t, s, "x")
	}
	if _, _, err := s.store(strings.NewReader("x")); !errors.Is(err, domain.ErrResponseStorageLimit) {
		t.Errorf("数の上限: %v", err)
	}
	bodies[0].Discard()
	mustStore(t, s, "x")

	// 書いている間は、1 つ分の上限を使っているものとして数える。
	s = newStore(t)
	s.limit = maxStoredBytes
	r, w := io.Pipe()
	done := make(chan error)
	go func() {
		_, _, err := s.store(r)
		done <- err
	}()
	_, _ = w.Write([]byte("x"))
	if _, _, err := s.store(strings.NewReader("x")); !errors.Is(err, domain.ErrResponseStorageLimit) {
		t.Errorf("大きさの上限: %v", err)
	}
	broken := errors.New("broken")
	w.CloseWithError(broken)
	if err := <-done; !errors.Is(err, broken) {
		t.Errorf("受信のエラー: %v", err)
	}
	if files(t, s) != 0 {
		t.Error("失敗したファイルが残った")
	}
	mustStore(t, s, "x")
}

// 書いている途中で終了しても、一時ファイルを残さない。
func TestBodyStore_CloseWhileStoring(t *testing.T) {
	s := newStore(t)
	kept := mustStore(t, s, "kept")
	r, w := io.Pipe()
	done := make(chan error)
	go func() {
		_, _, err := s.store(r)
		done <- err
	}()
	_, _ = w.Write([]byte("x"))
	s.close()
	w.Close()
	if err := <-done; !errors.Is(err, domain.ErrResponseDiscarded) {
		t.Errorf("書いている途中: %v", err)
	}
	if _, _, err := s.store(strings.NewReader("x")); !errors.Is(err, domain.ErrResponseDiscarded) {
		t.Errorf("終了後: %v", err)
	}
	if err := kept.SaveTo(filepath.Join(t.TempDir(), "a")); !errors.Is(err, domain.ErrResponseDiscarded) {
		t.Errorf("終了後の保存: %v", err)
	}
	if n := files(t, s); n != 0 {
		t.Errorf("%d 個残った", n)
	}
}

func TestRemoveLeftovers(t *testing.T) {
	dir := t.TempDir()
	c := NewClient(dir)
	for _, name := range []string{"response-1", "response-2", "other.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.RemoveLeftovers(); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "other.txt" {
		t.Errorf("残ったもの %v", entries)
	}
	if err := NewClient(filepath.Join(dir, "none")).RemoveLeftovers(); err != nil {
		t.Errorf("ディレクトリがないとき: %v", err)
	}
}

// 一時ファイルを作れないときのエラーに、パスを出さない。
func TestBodyStore_HidesPath(t *testing.T) {
	path := writeFile(t, "secret", "")
	_, _, err := newBodyStore(path).store(strings.NewReader("x"))
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("%v", err)
	}
}
