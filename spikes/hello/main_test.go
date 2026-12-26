package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestView(t *testing.T) {
	tt := ui.NewTester(view("ready"), 480, 320)
	if err := tt.Click("Increment"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("ready") || !tt.HasExactText("1") {
		t.Errorf("texts %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

// ライブラリを読めない環境ではスキップせずに落とす。CI で動くことの確認が目的のため。
func TestRecordLaunch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spike.db")
	for want := int64(1); want <= 2; want++ {
		version, launches, err := recordLaunch(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		if version == "" || launches != want {
			t.Errorf("version %q, launches %d, want %d", version, launches, want)
		}
	}
}
