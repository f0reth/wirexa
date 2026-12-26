# 段階 2: UDP

[計画の入口](README.md) に戻る。最小のプロトコルで、保存・イベント・画面・テストの型を決める。

## Go から戻すもの

| 対象 | 扱い |
|---|---|
| `domain/udp/encoding.go` とそのテスト | そのまま |
| `domain/udp/types.go` | json タグと RPC 用の記述を外す。受信データは `[]byte` |
| `application/udp/send_service.go`、`listener_service.go` | イベントを型付きポートにする |
| `infrastructure/udp/` のソケット | そのまま |
| `target_service.go`、`target_repository.go` | 作り直す (`udp_target` 表。並び順も表で持つ) |
| `internal/integration/udp_test.go` | adapters 経由をサービスの直接呼び出しに変える |

## 作業

- [x] 2-1 `feat(udp)`: domain・ソケット・送信・待ち受けを戻し、受信イベントを型付きポートにする。統合テストと、そのタスク・CI ジョブを戻す
- [x] 2-2 `feat(udp)`: ターゲットの保存 (追加、変更、削除、並べ替え)
- [x] 2-3 `feat(udp)`: 入力の検証と送信の組み立て。`application/udp/field-validation.ts`、`send.ts`、`domain/udp/types.ts` のうち Go にない規則
- [x] 2-4 `feat(ui)`: まとめて反映する仕組みと受信履歴 ([design.md](design.md#イベント-サービス--画面))。MQTT でも使う。非同期呼び出しと失敗の通知の型も決める
- [x] 2-5 `feat(udp)`: 送信フォームと待ち受けフォーム
- [x] 2-6 `feat(udp)`: 受信ログ (`ui.List`) と 16 進表示 (標準の `hex.Dump`。HTTP でも使う)
- [x] 2-7 `feat(udp)`: ターゲットのサイドバー (作成、名前の変更、削除、`Reorder` による並べ替え)
- [ ] 2-8 `docs`: 固まった型を `docs/native-ui.md` に書く

## 完了条件

- `main` の `frontend/e2e/ui/udp/` の `send`、`listen`、`targets` のケースが view テストにある
- `frontend/e2e/integration/udp/udp.spec.ts` の筋が統合テストにある
- `task dev` で送受信でき、ターゲットと並び順が再起動後も残る
