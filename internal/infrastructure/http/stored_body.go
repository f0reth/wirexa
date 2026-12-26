package httpinfra

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// 一時ファイルの上限。書いている間は、1 つ分の上限を使っているものとして数える。
const (
	maxStoredFiles       = 8
	maxStoredBytes int64 = 2 << 30
	storedPrefix         = "response-"
)

// bodyStore は、大きな本文を一時ファイルに置く。
type bodyStore struct {
	dir string
	// limit は 1 つの本文の上限。
	limit  int64
	bodies map[*storedBody]struct{}
	mu     sync.Mutex
	closed bool
}

func newBodyStore(dir string) *bodyStore {
	return &bodyStore{dir: dir, limit: domain.MaxResponseMB << 20, bodies: make(map[*storedBody]struct{})}
}

// removeLeftovers は前回の起動で残った一時ファイルを消す。dir を使うのは二重起動を防いだこのアプリだけなので、
// 持ち主は確かめない。
func (s *bodyStore) removeLeftovers() error {
	paths, err := filepath.Glob(filepath.Join(s.dir, storedPrefix+"*"))
	if err != nil {
		return err
	}
	var errs []error
	for _, path := range paths {
		errs = append(errs, os.Remove(path))
	}
	return errors.Join(errs...)
}

// store は r を上限まで一時ファイルに書く。capped は、上限を超えた分を捨てたことを示す。
func (s *bodyStore) store(r io.Reader) (body *storedBody, capped bool, err error) {
	b, err := s.reserve()
	if err != nil {
		return nil, false, err
	}
	defer b.release()
	size, capped, err := b.write(r)
	s.mu.Lock()
	b.size = size
	if err == nil && b.discarded {
		err = domain.ErrResponseDiscarded // 書いている間に終了した。
	}
	s.mu.Unlock()
	if err != nil {
		b.Discard()
		return nil, false, err
	}
	return b, capped, nil
}

func (s *bodyStore) reserve() (*storedBody, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, domain.ErrResponseDiscarded
	}
	total := s.limit
	for b := range s.bodies {
		total += b.size
	}
	if len(s.bodies) >= maxStoredFiles || total > maxStoredBytes {
		return nil, domain.ErrResponseStorageLimit
	}
	b := &storedBody{store: s, size: s.limit, refs: 2}
	s.bodies[b] = struct{}{}
	return b, nil
}

// close は残っている一時ファイルをすべて消し、新しいものを受け付けない。
func (s *bodyStore) close() {
	s.mu.Lock()
	s.closed = true
	bodies := make([]*storedBody, 0, len(s.bodies))
	for b := range s.bodies {
		bodies = append(bodies, b)
	}
	s.mu.Unlock()
	for _, b := range bodies {
		b.Discard()
	}
}

// storedBody は domain.StoredBody の実装。フィールドは store.mu で守る。
type storedBody struct {
	store *bodyStore
	path  string
	size  int64
	// refs は、持ち主 (Discard まで) と、書き込みや保存の途中の処理の数。0 になったら消す。
	refs      int
	discarded bool
}

func (b *storedBody) write(r io.Reader) (size int64, capped bool, err error) {
	if err = os.MkdirAll(b.store.dir, 0o700); err != nil {
		return 0, false, storeError(err)
	}
	f, err := os.CreateTemp(b.store.dir, storedPrefix+"*")
	if err != nil {
		return 0, false, storeError(err)
	}
	b.store.mu.Lock()
	b.path = f.Name()
	b.store.mu.Unlock()
	size, err = io.Copy(f, io.LimitReader(r, b.store.limit))
	if err = errors.Join(err, f.Close()); err != nil {
		return 0, false, storeError(err)
	}
	if size == b.store.limit {
		n, _ := io.ReadFull(r, make([]byte, 1)) //nolint:errcheck // 続きがあるかだけを見る
		capped = n > 0
	}
	return size, capped, nil
}

// SaveTo は dst に写す。
func (b *storedBody) SaveTo(dst string) error {
	s := b.store
	s.mu.Lock()
	if b.discarded {
		s.mu.Unlock()
		return domain.ErrResponseDiscarded
	}
	b.refs++
	path := b.path
	s.mu.Unlock()
	defer b.release()
	return copyFile(dst, path)
}

// Discard は持ち主の参照を手放す。
func (b *storedBody) Discard() {
	b.store.mu.Lock()
	first := !b.discarded
	b.discarded = true
	b.store.mu.Unlock()
	if first {
		b.release()
	}
}

func (b *storedBody) release() {
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	if b.refs--; b.refs > 0 {
		return
	}
	delete(b.store.bodies, b)
	if b.path != "" {
		_ = os.Remove(b.path) //nolint:errcheck // 残ったものは次の起動で消す
	}
}

// copyFile は src を dst に写す。途中で失敗しても dst の元の内容を失わないよう、隣に書いてから置き換える。
func copyFile(dst, src string) (err error) {
	in, err := os.Open(src) //nolint:gosec // G304: src は bodyStore が作った一時ファイル
	if err != nil {
		return storeError(err)
	}
	defer func() { _ = in.Close() }() //nolint:errcheck // 読み取り専用
	out, err := os.CreateTemp(filepath.Dir(dst), ".wirexa-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err == nil {
		err = os.Rename(out.Name(), dst)
	}
	if err != nil {
		_ = os.Remove(out.Name()) //nolint:errcheck // 元のエラーを返す
	}
	return err
}

// storeError は、一時ファイルのエラーからパスを除く。受信のエラーならそのまま包む。
func storeError(err error) error {
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		return fmt.Errorf("failed to store the response: %w", e.Err)
	}
	return fmt.Errorf("failed to read the response: %w", err)
}
