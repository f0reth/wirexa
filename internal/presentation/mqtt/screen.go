// Package mqttui は MQTT の画面を提供する。
package mqttui

import (
	"context"

	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/async"
)

const (
	// maxQueued は反映を待つメッセージの上限。スキャンで見つけたトピックも、別に同じ数まで待たせる。
	maxQueued = 5000
	// maxHistory と maxTopics は、接続ごとに画面に残すメッセージとトピックの上限。
	maxHistory = 5000
	maxTopics  = 500
)

var _ domain.Events = (*Screen)(nil)

// Connections はブローカーとの接続を扱う。Connect だけは通信を待たずに戻る。
type Connections interface {
	Connect(config domain.ConnectionConfig, subs ...domain.Subscription) (string, error)
	Disconnect(id string) error
	Subscribe(id, topic string, qos byte) error
	Unsubscribe(id, topic string) error
	Scan(ctx context.Context, id string) error
}

// event は接続からの通知。status があれば状態の変化、なければ message の受信を表す。
type event struct {
	status  *domain.ConnectionStatus
	message domain.Message
}

type foundTopic struct{ connID, topic string }

// Screen は MQTT の画面。Events のメソッドだけは、どの goroutine からでも呼べる。
type Screen struct {
	c      *ui.Context
	conns  Connections
	runner async.Runner
	// queue は、購読の変化と受信の前後関係を保つため、状態と受信を同じ列に並べる。
	queue    *async.Queue[event]
	topics   *async.Queue[foundTopic]
	sessions map[string]*session // プロファイルの ID で引く
	dropped  *ui.Signal[int]     // 溜めきれずに捨てたメッセージの数
	lastID   int
}

// New は Screen を作る。connect は、通知を events に送る Connections を作る。
func New(connect func(events domain.Events) Connections, runner async.Runner) *Screen {
	sc := &Screen{runner: runner, sessions: map[string]*session{}, dropped: ui.NewSignal(0)}
	post := func(fn func()) { sc.c.Post(fn) }
	sc.queue = async.NewQueue(maxQueued, post, sc.apply)
	sc.topics = async.NewQueue(maxQueued, post, sc.applyTopics)
	sc.conns = connect(sc)
	return sc
}

// ConnectionChanged は接続の状態を画面に反映する。
func (sc *Screen) ConnectionChanged(status domain.ConnectionStatus) {
	sc.queue.PushAlways(event{status: &status})
}

// MessageReceived は受信を履歴に加える。
func (sc *Screen) MessageReceived(message domain.Message) { sc.queue.Push(event{message: message}) }

// TopicFound はスキャンで見つけたトピックを一覧に加える。
func (sc *Screen) TopicFound(connectionID, topic string) {
	sc.topics.Push(foundTopic{connectionID, topic})
}

// session はプロファイルに対応する状態を返す。なければ作る。
func (sc *Screen) session(profileID string) *session {
	x, ok := sc.sessions[profileID]
	if !ok {
		x = newSession(sc)
		sc.sessions[profileID] = x
	}
	return x
}

// find は接続 connID の session を返す。つなぎ直す前の接続なら nil を返す。
func (sc *Screen) find(connID string) *session {
	for _, x := range sc.sessions {
		if x.connID == connID {
			return x
		}
	}
	return nil
}

func (sc *Screen) apply(events []event, dropped int) {
	added := map[*session][]entry{}
	for i := range events {
		e := &events[i]
		if e.status != nil {
			if x := sc.find(e.status.ID); x != nil {
				x.changed(e.status)
			}
			continue
		}
		// 反映する時点の購読で決めるので、ミュートはまだ反映していない受信にも効く。
		if x := sc.find(e.message.ConnectionID); x != nil && !x.isMuted(e.message.Topic) {
			sc.lastID++
			added[x] = append(added[x], entry{Message: e.message, id: sc.lastID})
		}
	}
	for x, entries := range added {
		x.setHistory(async.Prepend(x.history.Peek(), entries, maxHistory))
	}
	sc.dropped.Set(sc.dropped.Peek() + dropped)
}

func (sc *Screen) applyTopics(found []foundTopic, _ int) {
	added := map[*session][]string{}
	for _, f := range found {
		if x := sc.find(f.connID); x != nil {
			added[x] = append(added[x], f.topic)
		}
	}
	for x, topics := range added {
		x.addTopics(topics)
	}
}
