package httpinfra

import (
	"errors"
	"io"
	"io/fs"
	"path/filepath"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// fileSource は送るファイルの読み出し元。*os.File が満たす。
type fileSource interface {
	io.ReaderAt
	io.Closer
	Stat() (fs.FileInfo, error)
}

// sendFile は送信のために開いたファイル。開いた時点の大きさと更新時刻を覚えておき、変わっていないかを確かめる。
type sendFile struct {
	src  fileSource
	info fs.FileInfo
	name string
	// key は form-data の行のキー。
	key string
}

func newSendFile(open func(path string) (fileSource, error), path, key string) (*sendFile, error) {
	f := &sendFile{name: filepath.Base(path), key: key}
	src, err := open(path)
	if err != nil {
		return nil, f.fail(err)
	}
	info, err := src.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = domain.ErrFileUnavailable
	}
	if err != nil {
		_ = src.Close() //nolint:errcheck // 読み取り専用
		return nil, f.fail(err)
	}
	f.src, f.info = src, info
	return f, nil
}

// fail は、読めなかった理由を、パスを含まない FileError にする。
func (f *sendFile) fail(err error) error {
	reason := domain.ErrFileUnavailable
	switch {
	case errors.Is(err, domain.ErrFileChanged):
		reason = domain.ErrFileChanged
	case errors.Is(err, fs.ErrNotExist):
		reason = domain.ErrFileNotFound
	case isInUse(err):
		reason = domain.ErrFileInUse
	}
	return &domain.FileError{Err: reason, Name: f.name, Key: f.key}
}

// check は、開いた時点から変わっていないかを確かめる。
func (f *sendFile) check() error {
	info, err := f.src.Stat()
	if err != nil {
		return f.fail(err)
	}
	if info.Size() != f.info.Size() || !info.ModTime().Equal(f.info.ModTime()) {
		return f.fail(domain.ErrFileChanged)
	}
	return nil
}

// readAt は off から読む。最後まで読むときは、最後のバイトを返す前に変更を確かめる。変わっていれば本文は
// Content-Length に届かないので、誤った内容を最後まで送ることはない。
func (f *sendFile) readAt(p []byte, off int64) (int, error) {
	size := f.info.Size()
	p = p[:min(int64(len(p)), size-off)]
	if n, err := f.src.ReadAt(p, off); n < len(p) {
		if err == nil || errors.Is(err, io.EOF) {
			err = domain.ErrFileChanged // 開いたときより短い。
		}
		return 0, f.fail(err)
	}
	if off+int64(len(p)) == size {
		if err := f.check(); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}
