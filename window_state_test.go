package main

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo"

	"github.com/f0reth/Wirexa/internal/infrastructure/store"
	"github.com/f0reth/Wirexa/internal/testutil"
)

func TestWindowStates(t *testing.T) {
	st, _, err := store.Open(t.Context(), t.TempDir(), testutil.NoopLogger{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	w := windowStates{store: st}
	if states, err := w.LoadWindowStates(); err != nil || len(states) != 0 {
		t.Errorf("初回: %v %v", states, err)
	}
	// 項目が欠けると、拡大率の違う画面で位置が戻らない。
	want := map[string]mygo.WindowState{"main": {
		X: -10, Y: 20, Width: 900, Height: 700, Maximized: true, FullScreen: true,
		PixelX: -15, PixelY: 30, PixelWidth: 1350, PixelHeight: 1050,
	}}
	if err := w.SaveWindowStates(want); err != nil {
		t.Fatal(err)
	}
	if got, err := w.LoadWindowStates(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v %v, want %+v", got, err, want)
	}
	if err := st.SetSetting(t.Context(), windowStatesKey, "{"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.LoadWindowStates(); err == nil {
		t.Error("読めない値を受け入れた")
	}
}
