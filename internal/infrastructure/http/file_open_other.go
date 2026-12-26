//go:build !windows

package httpinfra

import "os"

// openFile は送信するファイルを開く。Windows 以外では他のプログラムの書き込みを止められないので、
// 送信中の変更は sendFile.check で見つける。
func openFile(path string) (*os.File, error) {
	return os.Open(path) //nolint:gosec // G304: path は利用者がダイアログで選んだファイル
}

// isInUse は、他のプログラムが書き込み中で開けなかったかを返す。Windows 以外では起きない。
func isInUse(error) bool { return false }
