package main

import (
	"context"
	"fmt"

	"github.com/egoist/mygo"

	"github.com/f0reth/Wirexa/internal/infrastructure/store"
)

const themeKey = "theme"

// theme は明暗の設定を DB に保存する presentation.Theme。一度も切り替えていなければ、OS の設定に従う。
type theme struct {
	store *store.Store
}

// load は保存した設定を返す。保存されていないか読めなければ、OS に従う設定を返す。
func (t theme) load() (mygo.ThemeSource, error) {
	value, ok, err := t.store.Setting(context.Background(), themeKey)
	if err != nil || !ok {
		return mygo.ThemeSystem, err
	}
	source := mygo.ThemeSource(value)
	if source != mygo.ThemeDark && source != mygo.ThemeLight {
		return mygo.ThemeSystem, fmt.Errorf("unknown theme %q", value)
	}
	return source, nil
}

func sourceOf(dark bool) mygo.ThemeSource {
	if dark {
		return mygo.ThemeDark
	}
	return mygo.ThemeLight
}

// Apply は表示を切り替える。
func (t theme) Apply(dark bool) { mygo.Theme.SetSource(sourceOf(dark)) }

// Save は次の起動のために保存する。
func (t theme) Save(dark bool) error {
	return t.store.SetSetting(context.Background(), themeKey, string(sourceOf(dark)))
}
