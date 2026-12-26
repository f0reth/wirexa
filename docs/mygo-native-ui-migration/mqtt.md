# 段階 3: MQTT

[計画の入口](README.md) に戻る。設計は [design.md](design.md#mqtt-の接続管理)。S5 の結論に従う。

## Go から戻すもの

| 対象 | 扱い |
|---|---|
| `domain/mqtt/` のトピック・QoS・ブローカー URL の検証、`broker_port.go` | そのまま |
| `domain/mqtt/types.go` | json タグと base64 を外し、7 種類の状態イベント型を `ConnectionStatus` にまとめる |
| `infrastructure/mqtt/paho_client.go` とそのテスト | `Connect` の打ち切りだけ直す。`net.Dialer` の `Cancel` で、`tcp` と `ssl` の接続試行をすぐ止める |
| `application/mqtt/service.go`、`subscription.go`、`topic_scan.go` | 作り直す |
| `application/mqtt/service_test.go` (2,883 行) | 振る舞いのケースだけを写す。ロックの順序を確かめるものは写さない |
| `profile_service.go`、`profile_repository.go` | 作り直す (`mqtt_profile` 表) |
| `internal/integration/mqtt_test.go` | サービスの直接呼び出しに変える |

## TS から移すもの

`frontend/src/application/mqtt/` のうち、Go との状態合わせのための処理 (`earlyStates`、`pendingSubscribes`、リロード後の `restore`) は移さない。

| 移植元 | 移すもの |
|---|---|
| `domain/mqtt/topic.ts`、`broker-url.ts`、`profile-validation.ts` | Go にない規則 |
| `messages.ts`、`message-buffer.ts` | 履歴の上限、フィルター、ミュート (反映する時点の購読で照合する)、停止後に届いたトピックを捨てること |
| `connections.ts`、`connection-state.ts` | 未接続のタブ、二重接続の防止、再接続、同じプロファイルのタブの置き換え、接続中は宛先を変えないこと、通知の重複抑止 |
| `subscriptions.ts` | ミュート、解除に失敗した購読を残すこと |
| `publish.ts`、`presets.ts`、`profiles.ts` | 発行、プリセット、並び順、最後のプロファイル |

## 作業

- [x] 3-1 `feat(mqtt)`: 規則とトランスポートを戻す
- [x] 3-2 `feat(mqtt)`: 接続・切断・自動再接続・終了 (新しい接続管理)
- [x] 3-3 `feat(mqtt)`: 発行・購読・張り直し
- [x] 3-4 `feat(mqtt)`: トピックスキャン (今と同じく専用の接続で `#` を購読する)
- [ ] 3-5 `test(mqtt)`: 統合テストを戻す
- [ ] 3-6 `feat(mqtt)`: プロファイルとプリセットの保存
- [ ] 3-7 `feat(mqtt)`: 画面の状態と反映 (タブ、履歴、フィルター、ミュート)。過負荷のテストを含む
- [ ] 3-8 `feat(mqtt)`: プロファイルのサイドバーと設定ダイアログ
- [ ] 3-9 `feat(mqtt)`: 購読とメッセージの一覧・詳細・コピー
- [ ] 3-10 `feat(mqtt)`: 発行フォームとプリセット
- [ ] 3-11 `feat(mqtt)`: スキャンの画面

## 完了条件

- `frontend/e2e/ui/mqtt/` の `messages`、`mqtt`、`profiles`、`publish` のケースが view テストにある
- `frontend/e2e/integration/mqtt/mqtt.spec.ts` の筋が統合テストにある
- S5 の並行ケースがユニットテストにあり、`-race` で通る
- `tools/e2e-broker` に対して、接続・購読・発行・スキャン・再接続を `task dev` で確かめた
