# 設計

[計画の入口](README.md) に戻る。

## 層

依存の向きは今と同じ (presentation → domain ← application, infrastructure)。

- `mygo/ui` を import するのは `internal/presentation/` だけ。
- `mygo/plugins/sqlite` を import するのは `internal/infrastructure/` だけ。
- `domain` と `application` は MyGo を import しない。

状態の持ち主は次のとおり。同じ状態を 2 か所に持たない。

| 状態 | 持ち主 |
|---|---|
| ツリー、プロファイル、ターゲット、プリセット、設定 | SQLite。application はキャッシュを持たない |
| 接続、購読、スキャン、待ち受け | application のサービス |
| 受信履歴、入力中の下書き、選択、ダイアログ | presentation の Signal |

## 保存 (SQLite)

`<ユーザーデータ>\v2\wirexa.db` の 1 ファイル。接続はアプリ全体で 1 つ (`sqlite.DB` は goroutine から安全に使え、操作は直列になる)。

```
%AppData%\Wirexa\            ← Wails 版。読まない、書かない
%AppData%\Wirexa\v2\
  ├── wirexa.db
  ├── wirexa.db.bak          ← 前回の起動時点のコピー
  └── logs\
%LocalAppData%\Wirexa\v2\http-sessions\   ← 打ち切ったレスポンスの一時ファイル
```

`App.Run` の前に `mygo.App.SetPath` で `v2` に向ける。レスポンスの一時ファイルは巨大で使い捨てなので、DB に入れずファイルのままにする。起動時の掃除は持ち主の生存を確かめずに消すため、Wails 版と場所を共有しない。

### スキーマ

```sql
CREATE TABLE node (
  id        TEXT PRIMARY KEY,
  parent_id TEXT REFERENCES node(id) ON DELETE CASCADE,  -- NULL は最上位
  position  INTEGER NOT NULL,
  kind      TEXT NOT NULL CHECK (kind IN ('folder', 'request')),
  name      TEXT NOT NULL,
  expanded  INTEGER NOT NULL DEFAULT 0,
  request   TEXT,                                        -- kind = 'request' のときだけ JSON
  CHECK ((kind = 'request') = (request IS NOT NULL))
) STRICT;
CREATE INDEX node_children ON node(parent_id, position);

CREATE TABLE mqtt_profile (id TEXT PRIMARY KEY, position INTEGER NOT NULL, /* 項目ごとの列 */) STRICT;
CREATE TABLE mqtt_preset  (id TEXT PRIMARY KEY, position INTEGER NOT NULL, /* 項目ごとの列 */) STRICT;
CREATE TABLE udp_target   (id TEXT PRIMARY KEY, position INTEGER NOT NULL, /* 項目ごとの列 */) STRICT;
CREATE TABLE setting      (key TEXT PRIMARY KEY, value TEXT NOT NULL) STRICT;
```

`node` は方針を示すもので、プロトコル別の表はそれぞれの段階で足す。

- **コレクションという種類はない。** 今のコレクションは、最上位に置いたフォルダーに当たる。フォルダーもリクエストも、最上位とフォルダーの間を自由に動かせる。リクエストは子を持てない (`Move` と作成のときに確かめる)。
- **`__root__` と `sidebar_layout` はなくなる。** サイドバーに並ぶのは `parent_id IS NULL` の行で、並びは `position`。
- リクエストの中身は項目ごとに検索しないので、JSON の 1 列にする。形式は infrastructure の DTO が決め、golden とラウンドトリップのテストを付ける (今の `stored_collection.go` のリクエスト部分)。
- 並び順は、変えた親の子だけ `position` を 0 から振り直す。
- `setting` はテーマ、最後の MQTT プロファイル、開いていたリクエスト、ウィンドウ状態 (`App.SetWindowStateStore` の実装) を持つ。
- パスワードと Bearer token は今と同じく平文で保存する。

### 操作

- 1 つの操作は 1 つの `TransactionFunc`。失敗すれば DB が元に戻すので、`unitOfWork`、`CachedStore`、重複回収、レイアウトの突合は作らない。
- 変更の後は、ツリーの一覧 (リクエストの中身を除く) を読み直して画面に渡す。画面側でツリーを継ぎはぎしない。中身は開くときに読む。
- 移動は `Move(id, parentID, beforeID)` の 1 つだけ。今の 3 経路 (`MoveItem` / `MoveSidebarEntry` / `MoveItemToSidebar`) をまとめる。`beforeID` は、その前に置く兄弟の ID で、空なら末尾 (S3)。並びの番号を使わないので、位置の補正は要らない。自分の子孫への移動は拒否する。
- DB の呼び出しは main スレッドで行わない。画面からの変更は 1 本の goroutine で順に実行し、連続した操作の順序を保つ。
- リポジトリのテストは、フェイクではなく `t.TempDir()` に開いた実物で行う。

実測 (このプラグインを `CGO_ENABLED=0` の `go test` で実行、Windows): 20 KB の行を 100 回コミットして約 240 ms、つまり 1 回約 2.4 ms。自動保存に十分なので、ジャーナルは既定の `DELETE` のままにする (`-wal` / `-shm` ができず、1 ファイルで済む)。外部キーは既定で有効。

### 破損とバックアップ

起動時に開いてから `PRAGMA quick_check` を実行する。**壊れたファイルでも `Open` は成功する**ので、検査を省けない (実測。`quick_check` がコード 26 を返した)。

| 起動時の状態 | 動作 |
|---|---|
| 正常 | `wirexa.db` を `wirexa.db.bak` へコピーして続ける (プラグインは `VACUUM INTO` を拒否する)。DB への書き込みを始める前に、一時ファイル経由で置き換える |
| 破損 (コード 11 / 26、または `quick_check` が `ok` 以外) | 閉じて `wirexa.db.corrupt-<日時>` に改名し、正常な `.bak` があればそこから、なければ空から始める。どちらにしたかをダイアログで知らせてからウィンドウを開く |
| DB がない、または空で、`.bak` がある | 復旧の途中で落ちた後なので、破損と同じく `.bak` から戻す |
| 開けない (権限、ロック、I/O) | 何も変えず、ダイアログを出して終了する。「読めない」を「ない」と扱わない。読み取り専用の DB は開けて読めるので、`user_version` に同じ値を書いて確かめる |

退避するときは `wirexa.db-journal` も一緒に動かす。残すと、次に置いた DB に適用されて壊れる。

### スキーマの変更

`PRAGMA user_version` に版を書く。データ移行はしない方針なので、版が違う DB は `wirexa.db.v<版>` に改名して空から始め、ダイアログで知らせる。配布を始めたら、この扱いを見直す。

## イベント (サービス → 画面)

`domain.Emitter` と文字列のイベント名をやめ、プロトコルごとの型付きポートにする。

- ポートの実装は presentation に置く。**呼び出し元を待たせず**、`Window.Update` で Signal に反映する。1.0 の `Window.Update` は完了を待たずに戻る。
- 受信メッセージのように件数が多いものは、まとめて反映する。上限は 2 段で、あふれ方が違う。

| 段 | 上限 | あふれたとき |
|---|---|---|
| 反映待ち | MQTT のメッセージ 5,000 件、スキャンのトピック 5,000 件、UDP 500 件 | 新着を捨てる |
| 履歴 | MQTT のメッセージ 5,000 件、トピック 500 件、UDP 500 件 | 古いものから捨てる |

- 溜まり始めてから 50 ms 後に 1 回反映する (S4)。
- 受信 1 件ごとのログは書かない。今は INFO で書いていて、高頻度の受信ではログの書き込みが増え続ける。
- 状態の変化は捨てない。前後関係を保つため、メッセージと同じ列に並べる。
- 反映する関数は goroutine の配線から切り離し、テストから直接呼べるようにする。
- ペイロードは `[]byte` のまま渡す。`EncodeMaybeBase64` と `PayloadBase64` / `BodyBase64` は消し、テキストか 16 進かは表示するときに決める。

## MQTT の接続管理

S5 で確かめ、この方式に決めた。

- 接続ごとに 1 つの goroutine が、状態・購読・スキャンを持つ。操作と paho のコールバックは、この goroutine へのメッセージになる。`opMu` と `stateMu` はなくなる。
- ブロックする paho の操作は、作業用の goroutine で 1 つずつ実行し、結果をメッセージで返す。`Disconnect` は待ち行列を飛ばし、進行中の `Connect` を打ち切れること。
- 受信メッセージは状態の goroutine を通さず、イベントのポートへ直接渡す。切断後に届いたものは、画面側が接続 ID を見て捨てる。
- **状態の通知は 1 種類** `ConnectionChanged(ConnectionStatus)` にする。スナップショットに、接続状態、購読、その変化を起こしたエラー (次のスナップショットには残さない) を入れる。今の 7 種類の状態イベントと、TS の `earlyStates` / `pendingSubscribes` (応答より先に届いたイベントの保管) が要らなくなる。`Connect` は通信を待たずに ID を返すので、画面はどの通知よりも先に ID を知っている。
- スキャンは `Scan(ctx, id)` を、止めるか失敗するまで戻らない呼び出しにする。通知や停止の操作を分けると、止めてすぐ始めたときに前のスキャンの通知と見分けられない。
- 切れている間の購読と解除は登録だけを変え、つながったときに反映する。
- `internal/domain/mqtt/broker_port.go` の `BrokerClient` の契約はそのまま使う。paho の実装は、接続試行をすぐ止められるようにする。

## ファイル参照とレスポンス

- **ファイル token をなくす。** `FileRegistry` は、WebView が侵害されても任意のファイルを読ませないためのもので (`docs/http-local-file-access-hardening.md`)、信頼境界がなくなれば守る相手がいない。ダイアログが返したパスを下書きがそのまま持ち、リクエストの JSON にも保存する。`NeedsReselect` もなくなる。
- 保存したパスのファイルが送信時になければ、どの項目のファイルかを示して選び直してもらう。画面には今と同じくファイル名を出し、実パスはツールチップで見せる。
- 残すもの: 送信中にファイルが変わったことの検出、Windows の共有モード、長いパス、通常ファイルかの確認、ログにパスを出さないこと。
- レスポンスの一時ファイルは、件数と総量の上限、送信・保存・破棄の直列化を残し、信用できない呼び出し元への対策だけを外す。`response_store.go` (518 行) は、どの処理がどちらに当たるかを仕分けてから直す。
- 旧データの変換 (`NormalizeForms`、`DropFileContents`、`Kind == ""` の読み替え) は消す。

## エディターと変換中の文字

`ui/editor` は、日本語の変換中の文字も `Buffer` に入れる (S2)。本文の版だけを見て動くと、未確定の文字を保存・検証する。

- 自動保存と JSON の検証は、`State.Version()` と `State.Composing()` の両方を見て、変換中は始めない。確定か取り消しの後に始める。
- 送信と終了時の保存は、変換中でも `Buffer` の内容をそのまま使う (見えているとおりに扱う)。
- 変換中に検証が動かないことをテストで確かめる。

## 起動と終了

- 起動: 二重起動の確認 → 保存先 → ログ → DB → サービス → ウィンドウ。失敗はダイアログで知らせて終了する。
- 終了: `App.Run` が戻った後に、MQTT → UDP → HTTP → 一時ファイルの掃除 → DB を閉じる、の順で行う。二重起動のロックはプロセスの終了まで保たれ、次の起動はそれを待つので、後始末で待つ処理には必ず上限を付ける。
- 自動保存は 500 ms 遅れるので、終了時に未保存の下書きを必ず書く。Windows のログオフ時は `App.Run` の後まで動ける保証がないため、ウィンドウの `OnClose` で保存待ちの列に入れ、列が空になるまで待つ (S6)。
- 保存用の goroutine は main スレッドを待たない。`OnClose` が保存を待っているので、互いに待ち合って固まる。
- `App.Run` が戻った後は、`Window.Update` に渡した関数が実行されない。後始末の処理はその結果を待たない。
- ログオフ時は `App.Run` の後の後始末が動かない。一時ファイルは次の起動で掃除する。
- Windows の MyGo は Ctrl+C を処理しないので、`signal.Notify` で受けて `App.Quit()` を呼ぶ。

## テスト

| 種類 | 方法 |
|---|---|
| domain / application | ユニットテスト。保存は `t.TempDir()` に開いた SQLite |
| 画面 | `ui.NewTester`。ポートの呼び出しと表示の両方を確かめ、`tt.Untracked()` が空であることも見る |
| 統合 (`integration` タグ) | サービスを直接呼ぶ。MQTT は組み込みの mochi-mqtt |
| 実ウィンドウ | [手動確認の一覧](README.md#手動確認の一覧) |
