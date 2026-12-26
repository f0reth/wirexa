package httpinfra

import (
	"errors"
	"os"
	"syscall"
)

// openFile は送信するファイルを、読み取りだけを共有して開く。開いている間は他のプログラムが書き込みも削除もできないので、
// 送る内容は開いた時点のまま変わらない。
func openFile(path string) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil,
		syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}

// 他のプログラムが書き込み用に開いているときのエラー (ERROR_SHARING_VIOLATION、ERROR_LOCK_VIOLATION)。
const (
	errSharingViolation syscall.Errno = 32
	errLockViolation    syscall.Errno = 33
)

// isInUse は、他のプログラムが書き込み中で開けなかったかを返す。
func isInUse(err error) bool {
	return errors.Is(err, errSharingViolation) || errors.Is(err, errLockViolation)
}
