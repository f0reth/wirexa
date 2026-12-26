package mqttui

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"

	cmn "github.com/f0reth/Wirexa/internal/domain"
	domain "github.com/f0reth/Wirexa/internal/domain/mqtt"
	"github.com/f0reth/Wirexa/internal/presentation/async"
	"github.com/f0reth/Wirexa/internal/presentation/widgets"
)

// entry は履歴の 1 件。id は画面の中で重ならない。
type entry struct {
	domain.Message
	id int
}

type subscription struct {
	domain.Subscription
	muted bool
}

// session は 1 つのプロファイルの接続と、その表示。切断しても、つなぎ直しても、購読と履歴は残る。
type session struct {
	screen  *Screen
	profile domain.Profile  // 最後につないだときの設定
	connID  string          // 最後に始めた接続
	next    *domain.Profile // 閉じ終わったら続けてつなぐ設定。なければ nil
	state   *ui.Signal[domain.State]
	subs    *ui.Signal[[]subscription] // 購読した順
	history *ui.Signal[[]entry]        // 新しい順
	// filter は履歴を絞り込むトピック。空なら絞り込まない。
	filter   *ui.Signal[string]
	scanning *ui.Signal[bool]
	stopScan context.CancelFunc
	topics   *ui.Signal[[]string] // スキャンで見つけた順
	// topic と qos は購読の入力。
	topic, qos *ui.Signal[string]
	selected   *ui.Signal[int]             // 選んだメッセージの id。なければ 0
	detail     *ui.Signal[*entry]          // 詳細に出すメッセージ
	follow     *ui.Signal[bool]            // 最も新しいメッセージを選び続ける
	atTop      *ui.Signal[bool]            // 一覧の上端を見ている
	list       *ui.ListElement[entry, int] // 表示していなければ nil
}

func newSession(sc *Screen) *session {
	return &session{
		screen:   sc,
		state:    ui.NewSignal(domain.StateClosed),
		subs:     ui.NewSignalFunc([]subscription(nil), nil),
		history:  ui.NewSignalFunc([]entry(nil), nil),
		filter:   ui.NewSignal(""),
		scanning: ui.NewSignal(false),
		stopScan: func() {},
		topics:   ui.NewSignalFunc([]string(nil), nil),
		topic:    ui.NewSignal(""),
		qos:      ui.NewSignal("0"),
		selected: ui.NewSignal(0),
		detail:   ui.NewSignal[*entry](nil),
		follow:   ui.NewSignal(false),
		atTop:    ui.NewSignal(true),
	}
}

func (x *session) fail(title string, err error) { widgets.NotifyError(x.screen.c, title, err) }

// do は通信を待つ操作を main スレッドの外で行い、結果を done に渡す。
func (x *session) do(work func() error, done func(err error)) {
	async.Run(x.screen.c, x.screen.runner, func() (struct{}, error) { return struct{}{}, work() },
		func(_ struct{}, err error) { done(err) })
}

func isNotFound(err error) bool {
	_, ok := errors.AsType[*cmn.NotFoundError](err)
	return ok
}

// live は、閉じ終わっていない接続があるかを返す。
func (x *session) live() bool { return x.state.Get() != domain.StateClosed }

// connect は p につなぎ、前の接続の購読を引き継ぐ。つながっているか途中なら何もしない。
func (x *session) connect(p domain.Profile) {
	if x.state.Peek() != domain.StateClosed {
		return
	}
	var subs []domain.Subscription
	for _, sub := range x.subs.Peek() {
		subs = append(subs, sub.Subscription)
	}
	if err := p.Validate(); err != nil {
		x.fail("Failed to connect to "+p.Name, err)
		return
	}
	id, err := x.screen.conns.Connect(p.Config(), subs...)
	if err != nil {
		x.fail("Failed to connect to "+p.Name, err)
		return
	}
	x.profile, x.connID = p, id
	x.state.Set(domain.StateConnecting)
}

// reconnect は、今の接続があれば閉じてから p につなぐ。
func (x *session) reconnect(p domain.Profile) {
	if x.live() {
		x.disconnect()
		x.next = &p
		return
	}
	x.connect(p)
}

// disconnect は接続を閉じる。接続の途中なら打ち切る。閉じ終わると changed が呼ばれる。
func (x *session) disconnect() {
	x.next = nil
	if x.state.Peek() >= domain.StateClosing {
		return
	}
	x.state.Set(domain.StateClosing)
	x.stopScan()
	id := x.connID
	// 返るエラーは「もうない」だけで、その理由は changed に届く。
	x.do(func() error { return x.screen.conns.Disconnect(id) }, func(error) {})
}

// changed は今の接続の状態を反映する。
func (x *session) changed(status *domain.ConnectionStatus) {
	if status.State < x.state.Peek() && x.state.Peek() >= domain.StateClosing {
		return // 閉じるよう頼む前の状態が、遅れて届いた。
	}
	x.state.Set(status.State)
	name := x.profile.Name
	switch status.State {
	case domain.StateClosed:
		x.stopScan()
		if status.Cause != nil {
			x.fail("Connection to "+name+" failed", status.Cause)
		}
		if next := x.next; next != nil {
			x.next = nil
			x.connect(*next)
			return
		}
	case domain.StateReconnecting:
		if status.Cause != nil {
			x.fail("Connection to "+name+" was lost", status.Cause)
		}
	}
	if status.State >= domain.StateClosing {
		return // 閉じ始めた後の購読は、画面だけで変えられる。
	}
	old := x.subs.Peek()
	subs := make([]subscription, len(status.Subscriptions))
	for i, sub := range status.Subscriptions {
		j := slices.IndexFunc(old, func(o subscription) bool { return o.Topic == sub.Topic })
		subs[i] = subscription{Subscription: sub, muted: j >= 0 && old[j].muted}
	}
	if status.State == domain.StateConnected && status.Cause != nil {
		for _, o := range old {
			if !slices.ContainsFunc(subs, func(s subscription) bool { return s.Topic == o.Topic }) {
				x.fail("Subscription to "+o.Topic+" was dropped", status.Cause)
			}
		}
	}
	x.setSubs(subs)
}

// subscribe は topic を購読する。購読できたら一覧に出て、done に true が渡る。
func (x *session) subscribe(topic string, qos byte, done func(ok bool)) {
	id := x.connID
	x.do(func() error { return x.screen.conns.Subscribe(id, topic, qos) }, func(err error) {
		if err != nil {
			x.fail("Failed to subscribe to "+topic, err)
		}
		done(err == nil)
	})
}

// unsubscribe は購読をやめる。解除できなければ、届き続けるので一覧に残す。
func (x *session) unsubscribe(topic string) {
	if x.state.Peek() >= domain.StateClosing {
		x.removeSub(topic)
		return
	}
	id := x.connID
	x.do(func() error { return x.screen.conns.Unsubscribe(id, topic) }, func(err error) {
		switch {
		case isNotFound(err):
			x.removeSub(topic) // 待つ間に接続が閉じた。
		case err != nil:
			x.fail("Failed to unsubscribe from "+topic, err)
		}
	})
}

func (x *session) removeSub(topic string) {
	x.setSubs(slices.DeleteFunc(slices.Clone(x.subs.Peek()), func(s subscription) bool { return s.Topic == topic }))
}

func (x *session) toggleMute(topic string) {
	subs := slices.Clone(x.subs.Peek())
	for i := range subs {
		if subs[i].Topic == topic {
			subs[i].muted = !subs[i].muted
		}
	}
	x.subs.Set(subs)
}

// isMuted は、topic に一致する購読がすべてミュートかを返す。一致する購読がなければ false を返す。
// 保持されたメッセージは、購読を知らせる通知より先に届くことがある。
func (x *session) isMuted(topic string) bool {
	muted := false
	for _, sub := range x.subs.Peek() {
		if domain.MatchTopic(sub.Topic, topic) {
			if !sub.muted {
				return false
			}
			muted = true
		}
	}
	return muted
}

func (x *session) setSubs(subs []subscription) {
	x.subs.Set(subs)
	x.checkFilter()
}

func (x *session) setHistory(history []entry) {
	x.history.Set(history)
	x.checkFilter()
}

// checkFilter は、選択肢から消えた絞り込みを外す。
func (x *session) checkFilter() {
	if f := x.filter.Peek(); f != "" && !slices.Contains(filterTopics(x.subs.Peek(), x.history.Peek()), f) {
		x.filter.Set("")
	}
}

// filterTopics は絞り込みの選択肢を返す。購読と、それに一致した受信のトピックが並ぶ。
func filterTopics(subs []subscription, history []entry) []string {
	received := map[string]bool{}
	for i := range history {
		received[history[i].Topic] = true
	}
	topics := map[string]bool{}
	for _, sub := range subs {
		topics[sub.Topic] = true
		for topic := range received {
			if domain.MatchTopic(sub.Topic, topic) {
				topics[topic] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(topics))
}

// filterHistory は filter に一致する受信だけを返す。
func filterHistory(history []entry, filter string) []entry {
	if filter == "" {
		return history
	}
	var out []entry
	for i := range history {
		if e := &history[i]; e.Topic == filter || domain.MatchTopic(filter, e.Topic) {
			out = append(out, *e)
		}
	}
	return out
}

// startScan は一覧を空にして、トピックのスキャンを始める。
func (x *session) startScan() {
	if x.scanning.Peek() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	x.stopScan = func() {
		cancel()
		x.stopScan = func() {}
		x.scanning.Set(false)
	}
	x.scanning.Set(true)
	x.topics.Set(nil)
	id := x.connID
	x.do(func() error { return x.screen.conns.Scan(ctx, id) }, func(err error) {
		if ctx.Err() != nil {
			return // 止めた後なので、次のスキャンが始まっているかもしれない。
		}
		x.stopScan()
		if err != nil {
			x.fail("Topic scan of "+x.profile.Name+" stopped", err)
		}
	})
}

// addTopics はスキャンで見つけたトピックを加える。止めた後に届いたものは捨てる。
func (x *session) addTopics(found []string) {
	if !x.scanning.Peek() {
		return
	}
	topics := slices.Clone(x.topics.Peek())
	seen := make(map[string]bool, len(topics))
	for _, topic := range topics {
		seen[topic] = true
	}
	for _, topic := range found {
		if !seen[topic] {
			seen[topic] = true
			topics = append(topics, topic)
		}
	}
	x.topics.Set(topics[max(0, len(topics)-maxTopics):])
}
