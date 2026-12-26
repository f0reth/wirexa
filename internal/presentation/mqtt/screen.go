// Package mqttui は MQTT の画面を提供する。
package mqttui

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/saved"
)

const (
	// maxQueued は反映を待つメッセージの上限。スキャンで見つけたトピックも、別に同じ数まで待たせる。
	maxQueued = 5000
	// maxHistory と maxTopics は、接続ごとに画面に残すメッセージとトピックの上限。
	maxHistory = 5000
	maxTopics  = 500

	defaultSubsWidth    = 32 // 全体に対する割合 (%)
	defaultDetailHeight = 220
	defaultTopicsHeight = 40 // 全体に対する割合 (%)
)

var (
	page = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(12), s.Padding(12))
	// row は、入りきらない分を次の行へ送る。
	row      = s.Of(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center))
	centered = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center))
	muted    = s.Of(s.TextColor(s.Palette.TextMuted))
)

var _ domain.Events = (*Screen)(nil)

// Connections はブローカーとの接続を扱う。Connect だけは通信を待たずに戻る。
type Connections interface {
	Connect(config domain.ConnectionConfig, subs ...domain.Subscription) (string, error)
	Disconnect(id string) error
	Publish(id, topic, payload string, qos byte, retain bool) error
	Subscribe(id, topic string, qos byte) error
	Unsubscribe(id, topic string) error
	Scan(ctx context.Context, id string) error
}

// Stores は画面が読み書きする保存先。
type Stores struct {
	Profiles saved.Store[domain.Profile]
	Last     LastProfile
	Presets  saved.Store[domain.Preset]
}

// event は接続からの通知。status があれば状態の変化、なければ message の受信を表す。
type event struct {
	status  *domain.ConnectionStatus
	message domain.Message
}

type foundTopic struct{ connID, topic string }

// Screen は MQTT の画面。Events のメソッドだけは、どの goroutine からでも呼べる。
type Screen struct {
	c        *ui.Context
	conns    Connections
	runner   async.Runner
	profiles *profileList
	publish  *publishForm
	tab      *ui.Signal[int]
	// queue は、購読の変化と受信の前後関係を保つため、状態と受信を同じ列に並べる。
	queue    *async.Queue[event]
	topics   *async.Queue[foundTopic]
	sessions map[string]*session // プロファイルの ID で引く
	dropped  *ui.Signal[int]     // 溜めきれずに捨てたメッセージの数
	lastID   int
	// subsWidth は左の欄 (購読とプリセット) の幅の割合 (%)、detailHeight は詳細の欄の高さ、
	// topicsHeight はスキャンの欄の高さの割合 (%)。
	subsWidth, detailHeight, topicsHeight *ui.Signal[float32]
}

// New は Screen を作る。connect は、通知を events に送る Connections を作る。
// runner は通信を実行し、saver はプロファイルなどの読み書きを頼まれた順に実行する。
func New(connect func(events domain.Events) Connections, stores Stores, runner, saver async.Runner) *Screen {
	sc := &Screen{
		runner: runner, tab: ui.NewSignal(0), sessions: map[string]*session{}, dropped: ui.NewSignal(0),
		subsWidth: ui.NewSignal[float32](defaultSubsWidth), detailHeight: ui.NewSignal[float32](defaultDetailHeight),
		topicsHeight: ui.NewSignal[float32](defaultTopicsHeight),
	}
	post := func(fn func()) { sc.c.Post(fn) }
	sc.queue = async.NewQueue(maxQueued, post, sc.apply)
	sc.topics = async.NewQueue(maxQueued, post, sc.applyTopics)
	sc.conns = connect(sc)
	sc.profiles = newProfileList(sc, stores.Profiles, stores.Last, saver)
	sc.publish = newPublishForm(sc, stores.Presets, saver)
	return sc
}

// Sidebar はプロファイルの一覧を作り、保存したものを読み込む。
func (sc *Screen) Sidebar() { sc.profiles.view() }

// Main は選んだブローカーの画面を作る。
func (sc *Screen) Main() {
	sc.c = ui.Current()
	// ダイアログで宛先を変えたら、宛先の欄も読み直す。
	type key struct {
		id     string
		edited int
	}
	ui.DynamicOn(func() key { return key{sc.profiles.Selected.Get(), sc.profiles.edited.Get()} }, func(k key) {
		p, ok := sc.profiles.Find(k.id)
		if !ok {
			ui.Column().Style(centered).Children(func() {
				ui.Text("Select a broker from the sidebar, or add one").Style(muted)
			})
			return
		}
		ui.Column().Style(page).Children(func() {
			x := sc.session(p.ID)
			sc.connectionBar(x, p)
			ui.Tabs(sc.tab, "Subscribe", "Publish").Label("MQTT")
			ui.TabPanels(sc.tab, func() { sc.subscribeView(x) }, func() { sc.publish.view(x) }).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
		})
	})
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

// forget は削除されたプロファイルの接続を閉じ、状態を捨てる。
func (sc *Screen) forget(profileID string) {
	sc.session(profileID).disconnect()
	delete(sc.sessions, profileID)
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
		x.watchTop()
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
