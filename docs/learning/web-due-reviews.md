# 復習期限一覧

契約は[仕様04](../specs/04-review.md#期限到来一覧)。初回だけを扱った[PR1時点のノート](../archive/web-due-reviews-stage1.md)は履歴に残す。

## 何のためか

`GET /web/reviews/due` で、本人の学習記録のうち次の段階を復習できるものを取得する。11月24日16時35分に保存した記録は、結果がなければ11月27日16時35分から段階1が表示される。段階1を保存すると、次は12月8日16時35分から段階2が表示される。

## 状態の流れ

一覧の取得による状態の更新はない。段階を進める操作は[復習結果の保存](web-review-results.md)を参照する。

## 呼び出しの流れ

1. `cmd/server/main.go:main` → `learningrecord/handler_web.go:RegisterWebRoutes`。Webセッション認証とオリジン保護の内側に登録する。
2. `learningrecord/handler_web.go:listDueReviews` → `learningrecord/review.go:Service.listDueReviews`。認証済みの本人IDを渡す。SQLは保存から72時間以上経過した本人の記録を対象にする。
3. SQLの `nextReviewStage` が `learning_record_reviews` を参照し、結果のない最小の段階を選ぶ。段階が残る記録について、保存日時から72・336・720時間のいずれかを足した期限を計算する。
4. 現在時刻以前の期限を、記録ID・テーマ・リポジトリ・段階とともに、期限の古い順、同時刻ならID昇順で返す。ハンドラはリポジトリがなければ `repository` を省略し、0件なら空配列、読み取りに失敗したら500 `internal_error` を返す。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `listDueReviews`（ハンドラ） | 本人の復習期限をJSONで返す | リクエスト、本人ID | 200と一覧、または500 | なし |
| `Service.listDueReviews` | 期限が来た本人の記録を読む | 本人ID、サービスの時計 | 記録ID、テーマ、リポジトリ、段階、期限の一覧、またはエラー | なし |

## なぜそうしたか

- 最も早い期限の条件 `created_at <= 現在 - 72時間` で先に絞ると、本人IDと保存日時の既存インデックスを利用できる。
- SQLで時間を足すため、夏時間をまたいでも実時間の間隔を保つ。並べ替えにも計算した期限を使うので、異なる段階を同じ基準で並べられる。

## 未決

[期限一覧の画面](due-reviews-screen.md)から取得する。[復習のメール通知](review-notification-log.md)は開発用の仮の宛先へのSMTP送信まで実装済み。[宛先の登録・確認API](review-notification-email.md)を実装済み。確認済み宛先での日次送信と配信停止は後続。ページ分割とインデックスは件数・負荷に応じて見直す。
