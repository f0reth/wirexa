package main

import "github.com/egoist/mygo"

// fileDialogs は OS のダイアログでファイルを選ばせる。
type fileDialogs struct{ app *app }

// Open は送るファイルを選ばせる。
func (d fileDialogs) Open() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.app.window, Title: "Select File"})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}
