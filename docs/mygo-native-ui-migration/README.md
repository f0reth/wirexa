# MyGo native UI への再設計計画

作成日: 2026-10-06 / 全面改訂: 2026-12-26 / 対象ブランチ: `mygo-native-ui` / 調査した MyGo: `v1.0.0-beta.16`

Wails v2 + SolidJS の Wirexa を、MyGo の native UI (package `ui`) だけのアプリに作り直す。UI の移植にとどめず、バグの温床になっていた Go 側の構造も同時に作り直す。

| 文書 | 内容 |
|---|---|
| この README | 決定事項、進め方、進み具合、リスク |
| [design.md](design.md) | 保存 (SQLite)、イベント、MQTT の接続管理、ファイル参照などの設計 |
| [spikes.md](spikes.md) | 作り始める前に確かめることと、その結論 |
| [udp.md](udp.md) / [mqtt.md](mqtt.md) / [http.md](http.md) | プロトコルごとの作業、移植元、完了条件 |

`docs/native-ui.md` と `docs/persistence.md` は MyGo 1.0 より前の UI と JSON ファイル保存を前提に書かれている。書き直すまで (下の 1-4) は、食い違う点はこの計画を優先する。

## なぜ作り直すか

`fix` コミットは、同じ状態を 2 か所以上に持つ場所に集中している (`collection_service.go` 22 件、TS の `connections.ts` 20 件、`mqtt/service.go` 16 件)。

| 原因 | 対処 |
|---|---|
| Go と TS の両方が接続・購読・ツリーの状態を持ち、イベントと RPC の応答の前後で食い違う | 状態の持ち主を 1 つにし、画面は通知されたスナップショットを表示するだけにする |
| 1 つのツリーをコレクション別ファイル、`__root__`、`sidebar_layout.json` に分けて保存し、巻き戻し・重複回収・突合で辻褄を合わせている | SQLite の 1 つの表にし、変更を 1 トランザクションにする |
| MQTT の 3 段ロックと、ロックを持ったままのイベント発行 | 接続ごとに 1 つの goroutine が状態を持つ |
| WebView を信用しないための仕組み (ファイル token、base64、文字列名のイベント) | WebView がなくなるので外す |

## 決定事項

| 項目 | 決定 |
|---|---|
| MyGo | `v1.0.0-beta.16` に固定して始める。**1.0 はまだベータで、`@latest` では `v0.11.1` が入る**ので、必ずバージョンを明示する。正式版が出たら上げる |
| UI | 1.0 の Signal 方式。view は 1 度だけ動いて要素を作り、変化は `ui.Signal` / `Show` / `For` で表す |
| 保存 | **JSON ファイルをやめ、MyGo の SQLite プラグイン (`plugins/sqlite`) の 1 つのデータベースにする** |
| 保存先 | ユーザーデータディレクトリの下の `v2`。Wails 版のデータには触れず、移行もしない |
| コレクション | **フォルダーと同じものにする。** ツリーはフォルダーとリクエストだけで、どちらも最上位にも、フォルダーの中にも置ける |
| 送信ファイル | **選んだファイルの実パスを DB に保存する。** 再起動後も選び直さずに送れる |
| エディター | `ui/editor` (色付け、行番号、エラーの波線、読み取り専用表示)。以前の「プレーンな `TextArea` + エラー一覧」案は取りやめる |
| OpenAPI | 機能ごとなくす |
| `identifier` | `com.f0reth.wirexa` (`mygo.json`)。配布後は変えない |
| CI | 検証は `ubuntu-latest`、リリースビルドは `windows-latest` |

## 進め方

- **ほぼ空にしてから、見直しながら戻す。** 段階 1 で Wails・`frontend/`・adapters・OpenAPI に加え、プロトコル別の Go パッケージもいったん消す。各プロトコルの段階で `git checkout main -- <パス>` で取り出し、design.md に合わせて直してから入れる。直さずに戻すのは、各文書で「そのまま」としたものだけ。
- **`main` を参照元にする。** TS は `git show main:frontend/src/...` で読む。
- **テストケースを先に写す。** Vitest・Playwright・既存の Go テストは、過去のバグの記録として使う。実装の細部 (ロック、巻き戻し、RPC の順序) を確かめているものは、設計がなくなれば写さない。写さなかったケースは、理由をコミットメッセージに書く。
- **1 項目 = 1 コミット** を目安にし、大きければ分ける。どのコミットでも `task lint` と `task test` が通ること。
- **API は `go doc` で確かめる。** 0.x の記事やコードは 1.0 では動かない。

## 進み具合

### 0. 確認

- [x] 0-1 未コミットの変更をコミットする
- [x] 0-2 [spikes.md](spikes.md) の S1〜S6 を確かめ、結論を書く。すべて合格したので、UI と保存の選択は変えない

### 1. 土台

- [x] 1-1 `refactor!`: Wails を外して MyGo の空のウィンドウにする
  - 消す: `frontend/`、`wails.json`、`build/`、`tools/gen-events/`、`internal/adapters/`、`internal/integration/`、`internal/{domain,application,infrastructure}/{http,mqtt,udp,openapi}/`、`internal/application/store/`、`wails_emitter.go`、`window_manager.go`、`window_state.go`、`emitter.go`、`events.go`、`docs/openapi-feature-plan.md`。アイコンは先に `resources/icon.png` へ移す。
  - 残す: ログ、`domain` の共通エラー、`internal/testutil/`、`tools/e2e-broker/`、`LICENSE`。
  - `main.go` / `app.go` / `mygo.json` / `Taskfile.yml` / `ci.yml` を MyGo 用に書き直す。統合テストのタスクとジョブは UDP で戻す。`release.yml` は消し、5-2 で作り直す。保存先は、起動するだけで Wails 版のフォルダーに `crash.log` を書かないよう、ここで `v2` に変える。
  - `.gitignore` に `/.mygo/` と `mygo_windows_*.syso` を足す。`go.mod` に `wailsapp` が残っていないことを確かめる。
- [x] 1-2 `feat`: 起動と終了 (二重起動の防止、起動失敗のダイアログ、`App.Run` の後の後始末)
- [x] 1-3 `feat(store)`: SQLite を開く処理、スキーマ、破損時の復旧、設定とウィンドウ状態の保存。`atomic_write.go`、`json_file.go`、`json_store.go`、`quarantine.go` を消す
- [x] 1-4 `docs`: `native-ui.md`、`persistence.md`、`architecture.md`、`testing.md` を新しい設計に書き直す
- [x] 1-5 `feat(ui)`: 枠 (プロトコル切り替え、サイドバーと本体の分割、テーマ、通知、確認ダイアログ) と最初の view テスト

### 2〜4. プロトコル

- [x] 2 UDP ([udp.md](udp.md))。保存・イベント・view テストの型をここで固める
- [x] 3 MQTT ([mqtt.md](mqtt.md))
- [x] 4 HTTP ([http.md](http.md))

### 5. 仕上げ

- [ ] 5-1 `test(ui)`: `e2e/ui/common/` の 5 spec 相当 (初期表示、切り替え、テーマの保存、キーボード操作)。アイコンボタンの `Label` と Tab 順を点検する
- [ ] 5-2 `ci`: `release.yml` を `go tool mygo build` で作り直す (元は `git show main:.github/workflows/release.yml`)
- [ ] 5-3 `chore`: `THIRD_PARTY_LICENSES.md` を作り直し、埋め込んだ Lucide (ISC) と SQLite を載せる
- [ ] 5-4 `docs`: `.claude/skills/` の Wails / SolidJS 前提を直す。`http-local-file-access-hardening.md` を消す
- [ ] 5-5 手動確認 (下の一覧) をすべて行い、この計画のディレクトリを消す

## 手動確認の一覧

view テストと統合テストで見られないもの。見つけたらここに足す。

- 日本語 IME (URL 欄、エディター、名前の変更)
- OS のファイルダイアログ、ウィンドウ位置の復元、二重起動
- 高頻度の MQTT 受信中の操作感
- インストーラーで入れたアプリの起動と、データが残ること

## リスク

| リスク | 対処 |
|---|---|
| MyGo 1.0 がベータで、正式版までに API が変わりうる | バージョンを固定し、更新は単独のコミットで行う。`ui` は presentation、`sqlite` は infrastructure に閉じ込める |
| データが 1 ファイルに集まり、破損の影響が全体に及ぶ | 起動時の検査とバックアップ ([design.md](design.md#破損とバックアップ)) |
| SQLite のネイティブライブラリを `go test` が初回にダウンロードする | CI で通るかを S1 で確かめる。アプリのビルドには同梱される |
| 作り直しで過去の修正が失われる | テストケースを先に写す |
| MQTT の作り直しがうまくいかない | S5 の試作で並行ケースが通った。実装もそのケースから始める |
