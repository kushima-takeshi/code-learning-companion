# 復習の終了・再開

契約は[仕様04](../specs/04-review.md#画面停止再開)。

## 何のためか

本人が、学習記録と結果を残したまま、その記録の復習を終えられるようにする。たとえば段階1を保存済みの記録を終了すると、段階2は期限一覧と日次通知の件数に出なくなる。再開すると元の段階2と期限で復習を続けられる。

## 状態の流れ

```mermaid
stateDiagram-v2
    state "復習を継続（終了日時なし）" as Active
    state "復習を終了（終了日時あり）" as Ended
    [*] --> Active
    Active --> Ended: ended=true で終了日時を保存
    Ended --> Ended: ended=true の再送で終了日時を保持
    Ended --> Active: ended=false で終了日時を消す
    Active --> Active: ended=false の再送は更新なし
```

完了状態は保存済みの3段階から求める。全段階完了と終了は同時に成り立つ。

## 呼び出しの流れ

1. `handler_web.go:RegisterWebRoutes` → `handler_review_end.go:Handler.setReviewEnded`。セッション認証とオリジン保護の後、UUIDと4 KiB以内の本文を検証する。
2. `handler_review_end.go:Handler.setReviewEnded` → `review_end.go:Service.setReviewEnded`。本人の学習記録をSQLの `FOR UPDATE` でロックし、終了状態が変わるときに終了日時を書き換える。
3. `review_end.go:Service.setReviewEnded` → `review.go:queryReviewStatus`。同じトランザクションで終了状態と未保存段階・期限を読み、コミット後に200で `review` を返す。
4. `review.go:Service.saveReview` は同じ行をロックする。終了中なら結果を挿入せず `handler_review.go:Handler.saveReview` が409 `review_ended` を返す。期限一覧と通知候補は終了中の記録を集計から外す。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `Handler.setReviewEnded` | 入力を検証して終了・再開を依頼 | 本人ID、パスのID、`ended` | 200と `review`、またはエラー | サービスを通じて終了日時 |
| `Service.setReviewEnded` | 本人の記録をロックして終了状態を保存 | 本人ID、記録ID、終了するか | 復習状態、またはエラー | 状態が変わるときだけ `review_ended_at` |
| `queryReviewStatus` | 詳細と更新応答で同じ状態を計算 | DBまたはトランザクション、本人ID、記録ID、現在時刻 | 完了、終了、未保存段階、期限と到来の有無 | なし |

## なぜそうしたか

- 結果保存と同じ行をロックすると、終了が先に確定した場合は待機中の保存要求も終了状態を確認できる。結果保存が先なら、終了APIは確定した結果を含む復習状態を返す。
- 再開時は日付をずらさない。終了中に元の期限を過ぎていれば、再開した時点で期限一覧へ戻る。

## 未決

画面は次のPR。通知を送る直前の件数の再確認と、記録削除後の送信抑止は未実装。
