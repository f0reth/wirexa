package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateDataDirs(t *testing.T) {
	base := t.TempDir()
	for range 2 { // 2 回目の起動でも同じ結果になる。
		dir, logs, err := createDataDirs(base)
		if err != nil {
			t.Fatal(err)
		}
		if dir != filepath.Join(base, "v2") || logs != filepath.Join(base, "v2", "logs") {
			t.Errorf("dir %q, logs %q", dir, logs)
		}
		if info, err := os.Stat(logs); err != nil || !info.IsDir() {
			t.Errorf("logs がない: %v", err)
		}
	}
	entries, err := os.ReadDir(base)
	if err != nil || len(entries) != 1 {
		t.Errorf("v2 の外に作った: %v %v", entries, err)
	}
}

func TestCreateDataDirs_Failure(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "v2"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := createDataDirs(base); err == nil {
		t.Error("ディレクトリを作れないのに成功した")
	}
}
