# 学習記録の削除

契約は [仕様06](../specs/06-data-lifecycle.md#学習記録の削除2026-12-13)。画面の配置は [仮の画面イメージ](../mockups/learning-record-delete-ui.png)。

## 何のためか

ログインした本人が、保存した学習記録をアプリから消せるようにする。たとえば復習結果が1件付いた記録を詳細で開き、「この記録を削除」からテーマと保存日時を確認して消すと、その記録と結果の行が消え、一覧へ戻って「学習記録を削除しました」と出る。消した記録は詳細・一覧・期限一覧・日次通知の候補・Bearer の取得から外れる。PRに紐付いていない記録も同じ手順で消せる。

## 状態の流れ

```mermaid
stateDiagram-v2
    state "詳細を表示" as Detail
    state "削除の確認欄" as Confirm
    state "削除を送信中" as Deleting
    state "一覧（完了通知）" as List
    state "行が無い" as Gone
    [*] --> Detail: 詳細を開く
    Detail --> Confirm: 「この記録を削除」
    Confirm --> Detail: 「キャンセル」
    Confirm --> Deleting: 「削除する」
    Deleting --> Confirm: 404・500・通信失敗
    Deleting --> GitHubログイン: 401
    Deleting --> List: 204
    List --> Gone: 一覧・期限一覧を再取得
    Gone --> Gone: 再削除・取得・結果保存・終了は 404
```

同じ `request_id` で学習記録を作り直す経路は、この削除の状態に含めない。

## 呼び出しの流れ

1. `frontend/src/learning/LearningRecordDetailSection.tsx:LearningRecordDetailSection` が詳細の問題・回答・解説の下に「この記録を削除」を出す。押すと確認欄を出す。
2. `frontend/src/learning/LearningRecordDetailSection.tsx:handleDelete` → `frontend/src/api/learningRecords.ts:deleteLearningRecord`。WebセッションCookie付きで `POST /web/learning-records/{id}/delete` を呼ぶ。本文は送らない。
3. `cmd/server/main.go:main` → `learningrecord/handler_web.go:RegisterWebRoutes`。セッション認証とオリジン保護の内側で受ける。Bearer の削除ルートは無い。
4. `handler_delete.go:Handler.deleteWeb` → `delete.go:Service.deleteLearningRecord`。Read Committed のトランザクションで、本人の `learning_records` 行を `FOR UPDATE` してから `DELETE` する。
5. `learning_record_reviews` は [000008](../../backend/migrations/000008_learning_record_reviews.up.sql) の `ON DELETE CASCADE` で一緒に消える。学習記録は S3 を使わない。
6. 行が無ければ404 `record_not_found`。成功は204 No Content。`Cache-Control: no-store`。DB障害は500 `internal_error`。
7. 204なら `frontend/src/App.tsx:App` の `onDeleted` が `navigate("/", true)` で一覧へ戻し、`LearningHistorySection` に完了通知を渡す。一覧と期限一覧はホームの再表示で取り直す。401は `App.tsx:handleSessionExpired`。404・500・通信失敗は詳細にとどまり、確認欄の下にエラーを出す。
8. 結果保存は `review.go:Service.saveReview`、終了・再開は `review_end.go:Service.setReviewEnded`。どちらも同じ行を `FOR UPDATE` する。削除が先に確定すると、待っていた保存と終了は行が無く404になる。
9. 一覧・詳細・期限一覧・`review_notification.go:Service.listDueReviewNotifications` は残っている行だけを読む。削除済みの記録は候補に入らない。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `deleteLearningRecord` | 削除APIを呼ぶ | パスのID、中断シグナル | `"deleted"`、401、404、またはエラー | APIを通じて記録 |
| `handleDelete` | 削除の応答を画面へ反映する | なし | なし | 送信・エラー表示。成功時は一覧へ戻す |
| `LearningRecordDetailSection` | 削除ボタンと確認欄を出す | パスのID、削除成功・セッション切れの処理 | 詳細画面 | 確認欄、送信状態 |
| `LearningHistorySection` | 削除後の完了通知を出す | `deletedNotice` | 一覧画面 | なし |
| `Handler.deleteWeb` | UUIDを検証して削除を依頼する | 本人ID、パスのID | 204、または400・404・500 | サービスを通じて記録 |
| `Service.deleteLearningRecord` | 本人の行をロックして消す | 本人ID、記録ID | `nil`、または `sql.ErrNoRows` やDBエラー | `learning_records`。結果は CASCADE |

## なぜそうしたか

- `POST` にした。既存の Web 書き込み（復習結果の保存、終了・再開）と、CORS の `Access-Control-Allow-Methods: GET, POST, OPTIONS` に揃えるため。成功は、本文の要らない失効APIと同じ204。
- セッションとオリジン保護を通す。仕様07はトークンによる記録削除を許可しない。Bearer だけの呼び出しは401になり、`/learning-records/{id}/delete` はルートが無い。
- 他人の記録と存在しないIDと二重削除は、同じ404 `record_not_found`。行の有無を応答で分けない。
- 結果保存・終了と同じ `FOR UPDATE` にすると、削除とそれらの更新が一つの行で直列になる。先に結果が保存されても、削除のコミットでその結果も CASCADE で消える。隔離水準は Read Committed。終了・再開と同じで、待ったあとは相手のコミットを見る。ロックできた行の `DELETE` が0件のときは成功にしない。同じトランザクションが行を持っているので、通常は1件消える。
- 同じ `request_id` の再送で記録が再作成されることの防止は、今回の削除では行わない。再送対策の保存済み行は、削除で一緒に無くなる。
- 削除ボタンは詳細だけに置き、復習欄の下ではなく問題・回答・解説のあとに置く。見返しの操作と消す操作を離す。
- 確認はブラウザの `confirm` ではなく画面内の欄にする。テーマと保存日時と復元不可を、同じ画面で読んでから確定できる。
- 完了通知は `App` の状態で渡す。削除成功は画面内の遷移で、通知メール確認のような外部リダイレクトではない。既存の `navigate` は `pushState(null)` なので location state は残らない。URLクエリは再読み込み後も残る。
- 確認欄を出しているあいだと送信中は、復習操作を止める。確認中に結果を保存するとホームへ移り、削除確認と競合する。詳細を離れると送信を中断する。
- 失敗時は詳細にとどめる。404は詳細取得と同じ「学習記録が見つかりませんでした」、それ以外は「学習記録を削除できませんでした」。401は既存のログイン表示へ戻す。
- 配色はオレンジ `#D97706` と濃いアンバー `#B45309`。文字は暗い色か、濃いアンバー地に白ではなく暗い文字を載せる。

## 未決

任意に取り込んだPR・添付の1件削除は [取り込んだ公開PRの削除](pr-snapshot-delete.md)。画面は未実装。アカウント削除は [アカウント削除](account-delete.md)。候補を選んだあと、送信するまでに件数が変わった場合の読み直しは [将来案](../../future-ideas.md#日次通知の送信直前に件数を再確認する)。2026-12-11のその将来案は、2026-12-13の削除にも当てはめる。この削除の受け入れは、候補選択から外れることまで。詳細の削除操作は [PlaywrightのE2E](playwright-review-e2e.md) で実スタックを確認する。CIへの組み込みは未実施。
