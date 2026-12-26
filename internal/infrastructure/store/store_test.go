package store

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"

	"github.com/f0reth/Wirexa/internal/testutil"
)

func mustOpen(t *testing.T, dir string, want Outcome) *Store {
	t.Helper()
	st, got, err := Open(t.Context(), dir, testutil.NoopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if got != want {
		t.Errorf("outcome %d, want %d", got, want)
	}
	return st
}

// session は 1 回の起動をまねる。value が空でなければ保存する。
func session(t *testing.T, dir string, want Outcome, value string) {
	t.Helper()
	st := mustOpen(t, dir, want)
	if value != "" {
		if err := st.SetSetting(t.Context(), "k", value); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}

func wantValue(t *testing.T, st *Store, want string) {
	t.Helper()
	got, ok, err := st.Setting(t.Context(), "k")
	if err != nil || got != want || ok != (want != "") {
		t.Errorf("Setting = %q, %t, %v, want %q", got, ok, err, want)
	}
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func hasPrefix(names []string, prefix string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, prefix) })
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// damage はページの中身を壊す。先頭が正しいので、開くことはできる。
func damage(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 100; i < len(data); i++ {
		data[i] = 0xff
	}
	write(t, path, string(data))
}

func TestOpen_KeepsDataAndBacksUpPreviousLaunch(t *testing.T) {
	dir := t.TempDir()
	session(t, dir, Opened, "first")
	if slices.Contains(files(t, dir), backupName) {
		t.Error("初回にコピーを作った")
	}
	session(t, dir, Opened, "second")
	// コピーは、この起動で書き込む前の中身。
	backup, _, err := openChecked(t.Context(), filepath.Join(dir, backupName))
	if err != nil {
		t.Fatal(err)
	}
	st := &Store{db: backup}
	wantValue(t, st, "first")
	_ = st.Close()

	wantValue(t, mustOpen(t, dir, Opened), "second")
	if got := files(t, dir); len(got) != 2 {
		t.Errorf("余分なファイルが残った: %v", got)
	}
}

func TestOpen_Corrupt(t *testing.T) {
	for name, corrupt := range map[string]func(t *testing.T, path string){
		"not a database": func(t *testing.T, path string) {
			t.Helper()
			write(t, path, strings.Repeat("garbage ", 1000))
		},
		"damaged pages": damage,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, fileName)
			session(t, dir, Opened, "saved")
			session(t, dir, Opened, "") // ここでコピーができる。
			corrupt(t, path)
			broken, _ := os.ReadFile(path)
			write(t, path+journalSuffix, "stale journal")

			st := mustOpen(t, dir, Restored)
			wantValue(t, st, "saved")
			names := files(t, dir)
			i := slices.IndexFunc(names, func(n string) bool { return strings.HasPrefix(n, fileName+".corrupt-") })
			if i < 0 {
				t.Fatalf("壊れた DB を残していない: %v", names)
			}
			if kept, _ := os.ReadFile(filepath.Join(dir, names[i])); !bytes.Equal(kept, broken) {
				t.Error("残した DB の中身が変わった")
			}
			if slices.Contains(names, fileName+journalSuffix) {
				t.Error("壊れた DB のジャーナルが、戻した DB の隣に残った")
			}
			_ = st.Close()
			wantValue(t, mustOpen(t, dir, Opened), "saved")
		})
	}
}

func TestOpen_CorruptWithoutUsableBackup(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T, backup string){
		"no backup": func(*testing.T, string) {},
		"corrupt backup": func(t *testing.T, backup string) {
			t.Helper()
			write(t, backup, strings.Repeat("garbage ", 1000))
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			session(t, dir, Opened, "lost")
			write(t, filepath.Join(dir, fileName), strings.Repeat("garbage ", 1000))
			prepare(t, filepath.Join(dir, backupName))
			session(t, dir, Reset, "new")
			wantValue(t, mustOpen(t, dir, Opened), "new")
		})
	}
}

// 復旧の途中で落ちた後は、DB がなくコピーだけがある。
func TestOpen_MissingWithBackupRestores(t *testing.T) {
	for name, lose := range map[string]func(t *testing.T, path string){
		"missing": func(t *testing.T, path string) {
			t.Helper()
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		},
		"empty": func(t *testing.T, path string) {
			t.Helper()
			write(t, path, "")
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, fileName)
			session(t, dir, Opened, "saved")
			session(t, dir, Opened, "")
			lose(t, path)
			write(t, path+journalSuffix, "stale journal")
			wantValue(t, mustOpen(t, dir, Restored), "saved")
			if names := files(t, dir); slices.Contains(names, fileName+journalSuffix) {
				t.Errorf("ジャーナルが残った: %v", names)
			}
		})
	}
}

func TestOpen_VersionChanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, fileName)
	for range 2 { // 2 回目は、退避先の名前が既にある。
		db, err := sqlite.Open(t.Context(), path, sqlite.OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Execute(t.Context(), "PRAGMA user_version = 999"); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		session(t, dir, VersionChanged, "new")
	}
	names := files(t, dir)
	if !slices.Contains(names, fileName+".v999") || !slices.Contains(names, fileName+".v999-2") {
		t.Errorf("前の版の DB を残していない: %v", names)
	}
	wantValue(t, mustOpen(t, dir, Opened), "new")
}

// 読めないことを、無いことや壊れていることと取り違えない。
func TestOpen_UnreadableChangesNothing(t *testing.T) {
	t.Run("directory", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, fileName, "x"), 0o750); err != nil {
			t.Fatal(err)
		}
		// 大きさを 0 と報告する OS でも、置き換えずに失敗する。
		if _, _, err := Open(t.Context(), dir, testutil.NoopLogger{}); err == nil {
			t.Error("開けないのに成功した")
		}
		if names := files(t, dir); !slices.Equal(names, []string{fileName}) {
			t.Errorf("ファイルを変えた: %v", names)
		}
	})
	t.Run("read only", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root は読み取り専用のファイルにも書ける")
		}
		dir := t.TempDir()
		path := filepath.Join(dir, fileName)
		session(t, dir, Opened, "saved")
		if err := os.Chmod(path, 0o400); err != nil {
			t.Fatal(err)
		}
		_, _, err := Open(t.Context(), dir, testutil.NoopLogger{})
		_ = os.Chmod(path, 0o600)
		if err == nil {
			t.Error("書き込めないのに成功した")
		}
		if names := files(t, dir); hasPrefix(names, fileName+".") {
			t.Errorf("ファイルを変えた: %v", names)
		}
		wantValue(t, mustOpen(t, dir, Opened), "saved")
	})
	t.Run("locked", func(t *testing.T) {
		dir := t.TempDir()
		session(t, dir, Opened, "saved")
		other, err := sqlite.Open(t.Context(), filepath.Join(dir, fileName), sqlite.OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if rows, err := other.Query(t.Context(), "PRAGMA locking_mode = EXCLUSIVE"); err != nil || rows.Values[0][0] != "exclusive" {
			t.Fatal(rows, err)
		}
		if _, err := other.Execute(t.Context(), "UPDATE setting SET value = 'saved'"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Open(t.Context(), dir, testutil.NoopLogger{}); err == nil {
			t.Error("ロックされているのに成功した")
		}
		_ = other.Close()
		if names := files(t, dir); hasPrefix(names, fileName+".") {
			t.Errorf("ファイルを変えた: %v", names)
		}
		wantValue(t, mustOpen(t, dir, Opened), "saved")
	})
}
