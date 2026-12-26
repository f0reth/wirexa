package httpinfra

import (
	"errors"
	"os"
	"strings"
	"testing"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// 開いている間は、他からの書き込みと削除を止め、読み取りは止めない。
func TestOpenFile_LocksWhileOpen(t *testing.T) {
	path := writeFile(t, "a.txt", "original")
	f, err := openFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.WriteFile(path, []byte("changed"), 0o600) == nil || os.Remove(path) == nil {
		t.Error("開いている間に変えられた")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Errorf("%q, %v", data, err)
	}
	f.Close()
	if err := os.Remove(path); err != nil {
		t.Errorf("閉じた後に消せない: %v", err)
	}
}

func TestDo_FileInUse(t *testing.T) {
	path := writeFile(t, "a.log", "line")
	w, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	_, err = newClient(t).Do(t.Context(), post("http://127.0.0.1:1", fileBody(path)))
	if !errors.Is(err, domain.ErrFileInUse) {
		t.Errorf("%v, want ErrFileInUse", err)
	}
}

func TestOpenFile_LongPath(t *testing.T) {
	dir := t.TempDir() + `\` + strings.Repeat("d", 200) + `\` + strings.Repeat("e", 200)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+`\a`, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := openFile(dir + `\a`)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}
