# 学習記録の削除

契約は [仕様06](../specs/06-data-lifecycle.md#学習記録の削除2026-12-13)。画面の確認は別のPR。

## 何のためか

ログインした本人が、保存した学習記録をアプリから消せるようにする。たとえば復習結果が1件付いた記録を削除すると、その記録と結果の行が消え、詳細・一覧・期限一覧・日次通知の候補・Bearer の取得から外れる。PRに紐付いていない記録も同じ手順で消せる。

## 状態の流れ

```mermaid
stateDiagram-v2
    state "学習記録がある" as Present
    state "行が無い" as Gone
    [*] --> Present: 保存
    Present --> Gone: 本人の削除が確定
    Gone --> Gone: 再削除・取得・結果保存・終了は 404
```

同じ `request_id` で学習記録を作り直す経路は、この削除の状態に含めない。

## 呼び出しの流れ

1. `cmd/server/main.go:main` → `learningrecord/handler_web.go:RegisterWebRoutes`。`POST /web/learning-records/{id}/delete` をセッション認証とオリジン保護の内側に登録する。Bearer の削除ルートは登録しない。
2. `auth/middleware.go:RequireAPIAuth` のあと、`handler_delete.go:Handler.deleteWeb` がパスのUUIDを検証する。不正なら400 `invalid_record_id`。本文は読まない。
3. `handler_delete.go:Handler.deleteWeb` → `delete.go:Service.deleteLearningRecord`。Read Committed のトランザクションで、本人の `learning_records` 行を `FOR UPDATE` してから `DELETE` する。
4. `learning_record_reviews` は [000008](../../backend/migrations/000008_learning_record_reviews.up.sql) の `ON DELETE CASCADE` で一緒に消える。学習記録は S3 を使わない。
5. 行が無ければ404 `record_not_found`。成功は204 No Content。`Cache-Control: no-store`。DB障害は500 `internal_error`。
6. 結果保存は `review.go:Service.saveReview`、終了・再開は `review_end.go:Service.setReviewEnded`。どちらも同じ行を `FOR UPDATE` する。削除が先に確定すると、待っていた保存と終了は行が無く404になる。
7. 一覧・詳細・期限一覧・`review_notification.go:Service.listDueReviewNotifications` は残っている行だけを読む。削除済みの記録は候補に入らない。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `Handler.deleteWeb` | UUIDを検証して削除を依頼する | 本人ID、パスのID | 204、または400・404・500 | サービスを通じて記録 |
| `Service.deleteLearningRecord` | 本人の行をロックして消す | 本人ID、記録ID | `nil`、または `sql.ErrNoRows` やDBエラー | `learning_records`。結果は CASCADE |

## なぜそうしたか

- `POST` にした。既存の Web 書き込み（復習結果の保存、終了・再開）と、CORS の `Access-Control-Allow-Methods: GET, POST, OPTIONS` に揃えるため。成功は、本文の要らない失効APIと同じ204。
- セッションとオリジン保護を通す。仕様07はトークンによる記録削除を許可しない。Bearer だけの呼び出しは401になり、`/learning-records/{id}/delete` はルートが無い。
- 他人の記録と存在しないIDと二重削除は、同じ404 `record_not_found`。行の有無を応答で分けない。
- 結果保存・終了と同じ `FOR UPDATE` にすると、削除とそれらの更新が一つの行で直列になる。先に結果が保存されても、削除のコミットでその結果も CASCADE で消える。隔離水準は Read Committed。終了・再開と同じで、待ったあとは相手のコミットを見る。ロックできた行の `DELETE` が0件のときは成功にしない。同じトランザクションが行を持っているので、通常は1件消える。
- 同じ `request_id` の再送で記録が再作成されることの防止は、今回の削除では行わない。再送対策の保存済み行は、削除で一緒に無くなる。

## 未決

画面での削除確認と、削除ボタンは別のPR。任意に取り込んだPR・添付の削除と、アカウント削除は別枠。退会時に通知の送信記録まで消すかは仕様06で未決。候補を選んだあと、送信するまでに件数が変わった場合の読み直しは [将来案](../../future-ideas.md#日次通知の送信直前に件数を再確認する)。2026-12-11のその将来案は、2026-12-13の削除にも当てはめる。この削除の受け入れは、候補選択から外れることまで。
