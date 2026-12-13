# 復習の終了・再開

契約は[仕様04](../specs/04-review.md#画面停止再開)。画面の配置は[仮の画面イメージ](../mockups/review-end.png)。

## 何のためか

本人が、学習記録と結果を残したまま、詳細画面からその記録の復習を終えられるようにする。たとえば段階1を保存済みの記録を終了すると、学習履歴に「終了」と表示され、段階2は期限一覧と日次通知の件数に出なくなる。詳細では問題・回答・解説を引き続き読める。「再開する」を押すと、元の段階2と期限で復習を続けられる。

## 状態の流れ

```mermaid
stateDiagram-v2
    state "復習を継続（終了日時なし）" as Active
    state "復習を終了（終了日時あり）" as Ended
    [*] --> Active
    Active --> Ended: 「復習を終える」で ended=true を送信し、終了日時を保存
    Ended --> Ended: ended=true の再送で終了日時を保持
    Ended --> Active: 「再開する」で ended=false を送信し、終了日時を消す
    Active --> Active: ended=false の再送は更新なし
```

「復習を終える」は継続中かつ未完了なら、期限前でも表示する。終了中は期限到来や全段階完了より「終了」を優先し、期限・説明文・結果ボタン・依頼文コピーを隠して「再開する」を表示する。

## 呼び出しの流れ

1. `frontend/src/learning/LearningRecordDetailSection.tsx:handleSetReviewEnded` → `frontend/src/api/learningRecords.ts:setReviewEnded`。WebセッションCookie付きの `POST /web/learning-records/{id}/review-end` に `ended` を送る。
2. `handler_web.go:RegisterWebRoutes` → `handler_review_end.go:Handler.setReviewEnded`。セッション認証とオリジン保護の後、UUIDと4 KiB以内の本文を検証する。
3. `handler_review_end.go:Handler.setReviewEnded` → `review_end.go:Service.setReviewEnded`。本人の学習記録をSQLの `FOR UPDATE` でロックし、終了状態が変わるときに終了日時を書き換える。
4. `review_end.go:Service.setReviewEnded` → `review.go:queryReviewStatus`。同じトランザクションで終了状態と未保存段階・期限を読み、コミット後に200で `review` を返す。
5. `frontend/src/learning/LearningRecordDetailSection.tsx:handleSetReviewEnded` は応答の `review` で詳細の復習欄を更新する。401は `frontend/src/App.tsx:handleSessionExpired` へ渡し、404や通信失敗では現在の表示を保ってエラーを出す。
6. `frontend/src/learning/LearningHistorySection.tsx:LearningHistorySection` は一覧APIが返す `review_ended` が真の行に「終了」を付ける。
7. `review.go:Service.saveReview` は同じ行をロックする。終了中なら結果を挿入せず `handler_review.go:Handler.saveReview` が409 `review_ended` を返す。期限一覧と通知候補は終了中の記録を集計から外す。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `handleSetReviewEnded` | 終了・再開の応答を画面へ反映 | 切り替え先の `ended` | なし | 詳細の `review`、送信・エラー表示 |
| `setReviewEnded`（TypeScript） | 終了・再開をAPIへ送信 | パスのID、`ended`、中断シグナル | `review`、401、404、またはエラー | APIを通じて終了日時 |
| `Handler.setReviewEnded` | 入力を検証して終了・再開を依頼 | 本人ID、パスのID、`ended` | 200と `review`、またはエラー | サービスを通じて終了日時 |
| `Service.setReviewEnded` | 本人の記録をロックして終了状態を保存 | 本人ID、記録ID、終了するか | 復習状態、またはエラー | 状態が変わるときだけ `review_ended_at` |
| `queryReviewStatus` | 詳細と更新応答で同じ状態を計算 | DBまたはトランザクション、本人ID、記録ID、現在時刻 | 完了、終了、未保存段階、期限と到来の有無 | なし |

## なぜそうしたか

- 結果保存と同じ行をロックすると、終了が先に確定した場合は待機中の保存要求も終了状態を確認できる。結果保存が先なら、終了APIは確定した結果を含む復習状態を返す。
- 再開時は日付をずらさない。終了中に元の期限を過ぎていれば、再開した時点で期限一覧へ戻る。
- 画面は更新応答の段階・期限・完了状態をそのまま使う。終了・再開と結果保存は送信状態を共有し、応答を待つ間はどちらも追加で送れない。詳細を離れると応答の待機を中断する。
- 状態変更に失敗した場合は、エラーを表示して同じボタンから再試行できる。終了・再開APIは同じ状態への再送を受け付ける。

## 未決

詳細画面の終了・再開は [PlaywrightのE2E](playwright-review-e2e.md) で、手元の PostgreSQL・Go・Vite に対して確認できる。CIへの組み込みと、履歴一覧の「終了」表示のブラウザ確認は未実施。通知を送る直前の件数の再確認は未実装（将来案）。削除した学習記録は候補選択から外れる。流れは [学習記録の削除](learning-record-delete.md)。
