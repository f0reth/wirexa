package main

import (
	"testing"

	"github.com/egoist/mygo"

	"github.com/f0reth/Wirexa/internal/infrastructure/store"
	"github.com/f0reth/Wirexa/internal/testutil"
)

func TestTheme(t *testing.T) {
	st, _, err := store.Open(t.Context(), t.TempDir(), testutil.NoopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	th := theme{store: st}
	if got, err := th.load(); err != nil || got != mygo.ThemeSystem {
		t.Errorf("初回: %v %v", got, err)
	}
	for dark, want := range map[bool]mygo.ThemeSource{true: mygo.ThemeDark, false: mygo.ThemeLight} {
		if err := th.Save(dark); err != nil {
			t.Fatal(err)
		}
		if got, err := th.load(); err != nil || got != want {
			t.Errorf("dark=%t: %v %v", dark, got, err)
		}
	}
	if err := st.SetSetting(t.Context(), themeKey, "blue"); err != nil {
		t.Fatal(err)
	}
	if got, err := th.load(); err == nil || got != mygo.ThemeSystem {
		t.Errorf("知らない値を受け入れた: %v %v", got, err)
	}
}
