package httpinfra

import (
	"bytes"
	"io"
	"sync"

	domain "github.com/f0reth/Wirexa/internal/domain/http"
)

// segment は本文の 1 区間。file が nil なら data を送る。
type segment struct {
	file *sendFile
	data []byte
}

func (g segment) size() int64 {
	if g.file != nil {
		return g.file.info.Size()
	}
	return int64(len(g.data))
}

// requestBody は、メモリ上のバイト列とファイルを並べた本文。ファイルの内容はメモリに載せず、送るときに読む。
//
// 開いたファイルは、本文を作った側と、読んでいるすべてのリーダーが手放したときに閉じる。
// net/http は Do が戻った後に別の goroutine でリーダーを閉じることがある。
type requestBody struct {
	segs   []segment
	length int64
	mu     sync.Mutex
	refs   int
	// err はファイルを読んで最初に起きたエラー。net/http は HTTP/1.1 と HTTP/2 で違う形に包むので、ここから取り出す。
	err error
}

func newRequestBody() *requestBody { return &requestBody{refs: 1} }

// Write は末尾にバイト列を足す。multipart.Writer の出力先になる。
func (b *requestBody) Write(p []byte) (int, error) {
	if n := len(b.segs); n > 0 && b.segs[n-1].file == nil {
		b.segs[n-1].data = append(b.segs[n-1].data, p...)
	} else {
		b.segs = append(b.segs, segment{data: bytes.Clone(p)})
	}
	b.length += int64(len(p))
	return len(p), nil
}

// appendFile は末尾にファイルを足す。以後、閉じるのは b の役目。
func (b *requestBody) appendFile(f *sendFile) {
	g := segment{file: f}
	b.segs = append(b.segs, g)
	b.length += g.size()
}

// release は参照を 1 つ手放し、最後ならファイルを閉じる。
func (b *requestBody) release() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.refs--; b.refs > 0 {
		return
	}
	for _, g := range b.segs {
		if g.file != nil {
			_ = g.file.src.Close() //nolint:errcheck // 読み取り専用
		}
	}
}

// reader は先頭から読むリーダーを返す。
func (b *requestBody) reader() (io.ReadCloser, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.refs == 0 {
		return nil, domain.ErrFileUnavailable // もうファイルを閉じている。
	}
	b.refs++
	return &bodyReader{body: b, segs: b.segs}, nil
}

// getBody は、リダイレクトや再試行で送り直すためのリーダーを返す。ファイルが変わっていれば送り直さない。
func (b *requestBody) getBody() (io.ReadCloser, error) {
	for _, g := range b.segs {
		if g.file == nil {
			continue
		}
		if err := g.file.check(); err != nil {
			return nil, b.fail(err)
		}
	}
	return b.reader()
}

// fail は最初のエラーを覚えて、err を返す。
func (b *requestBody) fail(err error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err == nil {
		b.err = err
	}
	return err
}

func (b *requestBody) fileError() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.err
}

// bodyReader は区間を順に読む。ReadAt を使うので、同じファイルを読む他のリーダーと位置が混ざらない。
type bodyReader struct {
	err  error
	body *requestBody
	segs []segment
	off  int64
	once sync.Once
}

func (r *bodyReader) Read(p []byte) (int, error) {
	if r.err != nil || len(p) == 0 {
		return 0, r.err
	}
	for len(r.segs) > 0 {
		g := r.segs[0]
		var n int
		if g.file == nil {
			n = copy(p, g.data[r.off:])
		} else {
			var err error
			if n, err = g.file.readAt(p, r.off); err != nil {
				r.err = r.body.fail(err)
				return 0, r.err
			}
		}
		if r.off += int64(n); r.off == g.size() {
			r.segs, r.off = r.segs[1:], 0
		}
		if n > 0 {
			return n, nil
		}
	}
	return 0, io.EOF
}

func (r *bodyReader) Close() error {
	r.once.Do(r.body.release)
	return nil
}
