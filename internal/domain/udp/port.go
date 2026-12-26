package udpdomain

import "context"

// Conn は待ち受け中のソケットの抽象。
type Conn interface {
	// ReadFrom は 1 つのパケットを b に読む。Close の後は net.ErrClosed を返す。
	ReadFrom(b []byte) (n int, addr string, err error)
	Close() error
}

// Socket は UDP ソケット操作の抽象。
type Socket interface {
	Send(host string, port int, data []byte) (int, error)
	Listen(port int) (Conn, error)
}

// Events は待ち受けの出来事を受け取る。受信用の goroutine から呼ばれ、呼び出し元を待たせてはならない。
type Events interface {
	// Received は 1 つのパケットの受信を知らせる。
	Received(msg Message)
	// ListenFailed は、頼んでいないのに port の待ち受けが止まったことを知らせる。
	ListenFailed(port int, err error)
}

// TargetRepository は送信先を、利用者が決めた順に保存する。
// Update、Delete、Move は、ID が見つからなければ NotFoundError を返す。
type TargetRepository interface {
	List(ctx context.Context) ([]Target, error)
	// Add は末尾に加える。
	Add(ctx context.Context, target Target) error
	Update(ctx context.Context, target Target) error
	Delete(ctx context.Context, id string) error
	// Move は id を beforeID の前へ動かす。beforeID が空なら末尾へ動かす。
	Move(ctx context.Context, id, beforeID string) error
}
