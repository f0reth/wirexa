# 段階 4: HTTP

[計画の入口](README.md) に戻る。設計は [保存](design.md#保存-sqlite) と [ファイル参照とレスポンス](design.md#ファイル参照とレスポンス)。

## Go から戻すもの

| 対象 | 扱い |
|---|---|
| `application/http/request_service.go` | 実行 ID と登録前のキャンセルをなくし、`ctx` で取り消す |
| `infrastructure/http/net_client.go`、`request_body.go`、`form_body.go`、`file_open_*.go` | token をパスに、base64 を `[]byte` に変え、旧データの変換を外す。`long_path.go` は Go のランタイムが長いパスに対応しているので戻さない |
| `infrastructure/http/response_store.go` | 上限と、保存と破棄の順序だけを残す。レスポンスがハンドル (`StoredBody`) を持つので、ID での追跡、期限、持ち主を確かめる秘密の値は要らない |
| `infrastructure/http/file_registry.go` | 消す。`selectedFileHandle` の変更の検出だけ残す |
| `domain/http/types.go` | json タグ、token、`NeedsReselect`、旧形式を外す。Wails の制約で分けていた項目を見直す |
| `infrastructure/http/stored_collection.go` | リクエストの JSON の DTO だけ残し、ファイル参照は実パスを保存する形に変える |
| `collection_service.go`、`sidebar_layout_service.go`、`reconcile.go`、`unit_of_work.go`、`collection_repository.go`、`sidebar_layout_repository.go` | 戻さない。`node` 表の上に作り直す |
| `collection_service_test.go` (2,249 行) | 操作の結果を確かめるケースだけを写す。巻き戻し・突合・`__root__` のものは写さない |
| `internal/integration/http_test.go`、`http_windows_test.go` | サービスの直接呼び出しに変える |

## TS から移すもの

| 移植元 | 移すもの |
|---|---|
| `domain/http/types.ts` | Go にない既定値と規則 |
| `application/http/request.ts` | 行の操作、ボディ種別ごとの内容の保持、URL とパラメーターの同期、送信中に別のリクエストへ移ったときの結果の扱い、500 ms の自動保存 |
| `application/http/active-request.ts` | 開いているリクエストが移動・削除されたときの追従。ID は全体で一意なので、移動では何もしなくてよい |
| `application/http/collections.ts` | ほとんど移さない。検索と変更の反映は DB の読み直しに変わる |
| `sidebar/` のツリーと D&D | 「何をどこへ落としたか」を `Move` の引数に変える関数。長押しドラッグは移さない |

## 作業

送信:

- [x] 4-1 `feat(http)`: 送信とレスポンスの一時ファイル
- [x] 4-2 `test(http)`: 統合テストを戻す
- [ ] 4-3 `feat(http)`: 下書きの編集ロジック
- [ ] 4-4 `feat(http)`: リクエストバー、パラメーター、ヘッダー、認証、設定
- [ ] 4-5 `feat(http)`: ボディ (JSON は `ui/editor` と `SetDiagnostics`、フォーム、ファイル) とドキュメント。ファイルダイアログは小さなポートの後ろに置く
- [ ] 4-6 `feat(http)`: 送信とキャンセル

レスポンス:

- [ ] 4-7 `feat(http)`: ステータス、ヘッダー、本文 (`ui/editor` の `ReadOnly`)、16 進、コピー
- [ ] 4-8 `feat(http)`: 打ち切りの表示、保存、破棄

コレクション:

- [ ] 4-9 `feat(http)`: `node` 表の操作 (作成、名前の変更、削除、`Move`、リクエストの更新、展開)
- [ ] 4-10 `feat(http)`: ツリーの表示、作成、名前の変更、削除、コンテキストメニュー
- [ ] 4-11 `feat(http)`: 開く、自動保存、起動時の復元、終了時の保存
- [ ] 4-12 `feat(http)`: D&D (S3 の結論に従う)

## 完了条件

- `frontend/e2e/ui/http/` の 12 spec のケースが view テストにある。`root-collection` は「最上位に置いたリクエスト」、コレクションの操作は「最上位のフォルダーの操作」と読み替える
- `frontend/e2e/integration/http/http.spec.ts` と `common/backend-integration.spec.ts` の筋が統合テストにある
- `Move` のテストが、同じ親の前後、別の親、最上位との出し入れ、自分の子孫、自分の前、別の親にいる `beforeID`、リクエストの中への移動 (拒否) を含む
- 保存したファイルのパスが再起動後も使えることと、ファイルがなくなっていたときの表示のテストがある
- エラー表示、キャンセル、打ち切り、ファイル送信を `task dev` で確かめた
