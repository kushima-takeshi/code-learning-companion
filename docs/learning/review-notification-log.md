# 復習のメール通知

契約は[仕様04](../specs/04-review.md#通知)。送信に切り替える前の挙動は[PR #94の記録](../archive/current-work-2026-11.md#復習の通知ログpr-94)に残す。

## 何のためか

期限到来の復習があるユーザーごとに、08:00 JST以降に1日1回、件数とアプリへのリンクをメールで送る。宛先は、そのユーザーが確認した本人のアドレス。たとえば11月27日の朝に、Aさんの復習期限が2件、Bさんの期限が1件来ていれば、Aさんの確認済みアドレスに「2件」、Bさんの確認済みアドレスに「1件」のメールが1通ずつ届く。確認済みアドレスがない人（未登録・確認待ちだけ）と停止中の人には送らない。本文には件数とリンクだけを載せる。

## 状態の流れ

```mermaid
stateDiagram-v2
    state "当日分の記録なし" as Unrecorded
    state "ユーザー行をロックして送信中" as Sending
    state "SMTPが受け付け、当日分を記録済み" as Recorded
    [*] --> Unrecorded
    Unrecorded --> Unrecorded: 08:00 JSTより前、期限到来なし、確認済みアドレスなし、配信停止中、または設定不足
    Unrecorded --> Sending: 期限到来あり、ロック取得後も当日行なし・配信中
    Sending --> Recorded: SMTP受け付け後に挿入・コミット成功
    Sending --> Unrecorded: 送信失敗、または送信後に記録が残らなかった
    Recorded --> Unrecorded: 次のJST日付の判定へ
```

## 呼び出しの流れ

1. `cmd/server/main.go:main` は `config/config.go:Load` の設定から配信用の値を作る。ホストと送信元がそろったときに `SMTPMailSender` を渡す。リンクには `config.CORSOrigin` を渡す。
2. `cmd/server/main.go:main` → `learningrecord/review_notification_schedule.go:RunReviewNotificationSchedule` → 同ファイルの `runReviewNotificationOnce`。起動直後と以降1時間ごとに通知を確認し、エラー時も次の間隔を待つ。停止コンテキストのキャンセルで終える。
3. `learningrecord/review_notification_schedule.go:runReviewNotificationOnce` → `learningrecord/review_notification.go:Service.SendDueReviewNotifications`。08:00 JST以降に `Service.listDueReviewNotifications` を呼ぶ。PostgreSQLで、期限一覧と同じ `nextReviewStage` と `reviewDueAt` を使い、当日行がないユーザーごとの期限到来件数を読む。[終了中の復習](review-end.md)は件数から除く。確認済みアドレスがない、または配信停止中のユーザーは候補から除く。候補がいて設定が不足していればスキップをログに出す。
4. `learningrecord/review_notification.go:Service.SendDueReviewNotifications` → 同ファイルの `Service.sendReviewNotification`。ユーザー行を `SELECT ... FOR UPDATE` でロックし、別のSELECTで当日行を再確認する。当日行がなければ、続けて `review_notification_emails` の行をロックして確認済みアドレスと停止状態を読み直す。確認済みアドレスがあり配信中なら、そのアドレスへSMTPで送り、成功時に同じトランザクションで `review_notification_days` に挿入してコミットする。失敗分をまとめて返すまでに、他の対象ユーザーの処理も続ける。
5. `learningrecord/review_notification.go:Service.sendReviewNotification` → `learningrecord/review_notification_smtp.go:SMTPMailSender.Send`。単一のアドレスか検証してから送る。SMTPがSTARTTLSを広告すれば暗号化する。ユーザー名とパスワードの両方があれば認証する。MIMEで日本語の件名とプレーンテキストの本文を組み立て、SMTPのDATAが受け付けられたら成功を返す。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `RunReviewNotificationSchedule` | 起動時と定期実行をつなぐ | 停止コンテキスト、間隔、時計、通知処理、ロガー | なし | なし |
| `runReviewNotificationOnce` | 1回分を呼ぶ | 停止コンテキスト、スケジュール設定 | 続行なら `true`、キャンセルなら `false` | 失敗ログ |
| `Service.SendDueReviewNotifications` | 実行時刻・未設定を判断し、対象ごとに通知を試す | 確認時刻、sender、宛先、URL、ロガー | エラーまたは `nil` | 未設定時のスキップログ |
| `Service.listDueReviewNotifications` | 当日の未記録で、確認済みアドレスがあり配信停止中でないユーザーを集計する | 確認時刻、JSTの日付文字列 | ユーザーIDと件数の一覧、またはエラー | なし |
| `Service.sendReviewNotification` | ロック中に当日行・確認済みアドレス・停止状態を読み直し、そのアドレスへ送信する | 時刻、JSTの日付文字列、対象、配信設定 | エラーまたは `nil` | 送信成功時の `review_notification_days`、記録失敗ログ |
| `SMTPMailSender.Send` | 渡された単一の宛先にメールを送る | 宛先・件名・本文 | SMTPの結果 | SMTPサーバーへの送信 |

## なぜそうしたか

- 起動時にも確認するため、昼に起動してもその日の初回通知を出せる。2026-11-27の08:00 JSTはUTCでは前日の23:00なので、`notified_on` にはJSTの `YYYY-MM-DD` を渡す。
- ユーザー行をロックしてから当日行を読み直すと、並行実行が同じ候補を選んでも、先に成功した実行のコミットを後続が確認できる。ロックはユーザー単位で、宛先も1件、件数も少ないためSMTP送信中まで保持する。ロックの順番はユーザー行、宛先行で、停止の処理と同じ。確認リンクが送信の直前に開かれていれば、読み直した新しいアドレスへ送る。SMTPの通信全体は15秒を上限とする。
- SMTPが受け付けた後に記録するので、送信失敗は未記録のまま次の実行で再試行できる。SMTPの受け付けは最終到達の保証ではない。受け付け後にINSERTやCOMMITが失敗し、行が残らなければ同日にもう一度届くことがある。ログで再送の可能性を知らせる。送信前に当日行を予約すると送信失敗も済んだ扱いになるため、予約はしない。
- PR #94のログ時代の当日行も同じ主キーで重複を防ぐ。切り替え前に当日行ができていれば、そのユーザーのSMTP送信は翌JST日付からになる。既存の列名 `logged_at` には通知判定に渡された時刻を保存する。
- メールへのリンクはフロントURLと同じ `CORS_ORIGIN` を使う。未設定時は `http://localhost:5173`。

### Mailpitで確認する

SMTPは1025、受信箱のWeb UIは8025を使う。[MailpitのDocker設定](https://mailpit.axllent.org/docs/install/docker/)。

1. `docker compose up -d mailpit` で起動する。`.env.example` のSMTP設定例を有効にし、APIをホストで動かす場合は `SMTP_HOST=localhost`、Compose内なら `SMTP_HOST=mailpit` を指定する。ポートは `1025`、認証情報は空にする。ホストと送信元だけを設定した場合の既定ポートは `587`。
2. ホームの「復習通知のメール」で宛先を登録し、Mailpitに届いた確認リンクを開いて確認済みにする。期限到来の復習があり、当日分が未記録のテストデータで、08:00 JST以降にAPIを起動する。昼の起動でも確認できる。
3. `http://localhost:8025` で、宛先が、そのユーザーの確認済みアドレスであることと、本文の件数・リンクを確認する。未登録・確認待ちだけ・停止中のユーザーには届かないことも確かめる。同じJST日にAPIを再起動しても通数が増えないことを確認する。

## 実サーバー確認（2026-12-09）

2026-12-09 16:55〜16:56 JST、Grok Botが自分のコンピューターで、実GoサーバーとMailpit（main `de914fb`、[PR #101](https://github.com/kushima-takeshi/code-learning-companion/pull/101)の取り込み後）を使って確認した。

- 確認済みアドレスのユーザーAに「復習のお知らせ」が1通届いた。本文は「期限到来の復習: 2件」とアプリへのリンクで、期限前の記録は件数に入らなかった。
- 確認待ちだけのユーザーBと、停止中のユーザーCには届かなかった。`review_notification_days` はAの1行だけだった。
- 同じJST日にAPIを再起動しても、通数は増えなかった。Cが配信を再開すると、再起動後にCへ1件のメールが届いた。
- 代わりに使ったもの: 偽のS3（起動時のバケット確認用）、GitHub OAuthの代わりにDBへ入れたセッション、DBへ入れた連携トークン、期限到来にするための `learning_records.created_at` の4日前への移動。
- 未確認: ブラウザの画面、本物のGitHubログイン、08:00 JSTより前の判定。

## 未決

[登録・確認と配信停止](review-notification-email.md)は実装済み。日次通知は本人の確認済みアドレスへ送る。送信直前の件数の再確認は未実装（将来案）。削除した学習記録は候補選択から外れる。流れは [学習記録の削除](learning-record-delete.md)。[終了・再開APIの追加前の挙動](../archive/review-before-review-end.md)は履歴に残す。退会時は送信記録も [仕様06](../specs/06-data-lifecycle.md#アカウント削除2026-12-21) のとおり一緒に消す。同じJST日の再登録による再送は許容する。
