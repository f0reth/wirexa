package httpdomain

import (
	"errors"
	"fmt"
)

// 送るファイルについてのエラー。FileError に包んで返す。
var (
	ErrFileNotFound    = errors.New("the file no longer exists: select it again")
	ErrFileUnavailable = errors.New("the file cannot be read")
	ErrFileChanged     = errors.New("the file changed while it was being sent")
	ErrFileInUse       = errors.New("another program is writing to the file")
)

// 受け取った本文についてのエラー。
var (
	ErrResponseStorageLimit = errors.New("too many large responses are kept: discard one and send again")
	ErrResponseDiscarded    = errors.New("the full response is no longer available: send the request again")
)

// FileError は、どのファイルを送れなかったかを示す。ログにも出るので、パスは持たせない。
type FileError struct {
	Err error
	// Name はファイル名。
	Name string
	// Key は form-data の行のキー。本文全体がファイルのときは空。
	Key string
}

func (e *FileError) Error() string {
	if e.Key == "" {
		return fmt.Sprintf("%s: %v", e.Name, e.Err)
	}
	return fmt.Sprintf("%s (field %q): %v", e.Name, e.Key, e.Err)
}

func (e *FileError) Unwrap() error { return e.Err }
