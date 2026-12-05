# 復習のメール通知

契約は[仕様04](../specs/04-review.md#通知)。送信に切り替える前の挙動は[PR #94の記録](../archive/current-work-2026-11.md#復習の通知ログpr-94)に残す。

## 何のためか

期限到来の復習があるユーザーごとに、08:00 JST以降に1日1回、件数とアプリへのリンクをメールで送る。たとえば11月27日の朝にあるユーザーの復習期限が2件、別のユーザーの期限が1件来ていれば、開発用に設定した同じ宛先に「2件」と「1件」のメールが1通ずつ届く。本文には件数とリンクだけを載せる。

## 状態の流れ

```mermaid
stateDiagram-v2
    state "当日分の記録なし" as Unrecorded
    state "ユーザー行をロックして送信中" as Sending
    state "SMTPが受け付け、当日分を記録済み" as Recorded
    [*] --> Unrecorded
    Unrecorded --> Unrecorded: 08:00 JSTより前、期限到来なし、配信停止中、または設定不足
    Unrecorded --> Sending: 期限到来あり、ロック取得後も当日行なし・配信中
    Sending --> Recorded: SMTP受け付け後に挿入・コミット成功
    Sending --> Unrecorded: 送信失敗、または送信後に記録が残らなかった
    Recorded --> Unrecorded: 次のJST日付の判定へ
```

## 呼び出しの流れ

1. `cmd/server/main.go:main` は `config/config.go:Load` の設定から配信用の値を作る。ホスト・送信元・宛先がそろったときに `SMTPReviewMailSender` を渡す。リンクには `config.CORSOrigin` を渡す。
2. `cmd/server/main.go:main` → `learningrecord/review_notification_schedule.go:RunReviewNotificationSchedule` → 同ファイルの `runReviewNotificationOnce`。起動直後と以降1時間ごとに通知を確認し、エラー時も次の間隔を待つ。停止コンテキストのキャンセルで終える。
3. `learningrecord/review_notification_schedule.go:runReviewNotificationOnce` → `learningrecord/review_notification.go:Service.SendDueReviewNotifications`。08:00 JST以降に `Service.listDueReviewNotifications` を呼ぶ。PostgreSQLで、期限一覧と同じ `nextReviewStage` と `reviewDueAt` を使い、当日行がないユーザーごとの期限到来件数を読む。配信停止中のユーザーは候補から除く。候補がいて設定が不足していればスキップをログに出す。
4. `learningrecord/review_notification.go:Service.SendDueReviewNotifications` → 同ファイルの `Service.sendReviewNotification`。ユーザー行を `SELECT ... FOR UPDATE` でロックし、別のSELECTで当日行を再確認する。当日行がなければ停止状態も読み直し、配信中ならSMTPへ送り、成功時に同じトランザクションで `review_notification_days` に挿入してコミットする。失敗分をまとめて返すまでに、他の対象ユーザーの処理も続ける。
5. `learningrecord/review_notification.go:Service.sendReviewNotification` → `learningrecord/review_notification_smtp.go:SMTPReviewMailSender.Send`。設定と一致する単一の宛先を検証し、同ファイルの `SMTPMailSender.Send` へ渡す。SMTPがSTARTTLSを広告すれば暗号化する。ユーザー名とパスワードの両方があれば認証する。MIMEで日本語の件名とプレーンテキストの本文を組み立て、SMTPのDATAが受け付けられたら成功を返す。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `RunReviewNotificationSchedule` | 起動時と定期実行をつなぐ | 停止コンテキスト、間隔、時計、通知処理、ロガー | なし | なし |
| `runReviewNotificationOnce` | 1回分を呼ぶ | 停止コンテキスト、スケジュール設定 | 続行なら `true`、キャンセルなら `false` | 失敗ログ |
| `Service.SendDueReviewNotifications` | 実行時刻・未設定を判断し、対象ごとに通知を試す | 確認時刻、sender、宛先、URL、ロガー | エラーまたは `nil` | 未設定時のスキップログ |
| `Service.listDueReviewNotifications` | 当日の未記録かつ配信停止中でないユーザーを集計する | 確認時刻、JSTの日付文字列 | ユーザーIDと件数の一覧、またはエラー | なし |
| `Service.sendReviewNotification` | ロック中に当日行と停止状態を再確認して送信する | 時刻、JSTの日付文字列、対象、配信設定 | エラーまたは `nil` | 送信成功時の `review_notification_days`、記録失敗ログ |
| `SMTPReviewMailSender.Send` | 設定した宛先1件にメールを送る | 宛先・件名・本文 | SMTPの結果 | SMTPサーバーへの送信 |

## なぜそうしたか

- 起動時にも確認するため、昼に起動してもその日の初回通知を出せる。2026-11-27の08:00 JSTはUTCでは前日の23:00なので、`notified_on` にはJSTの `YYYY-MM-DD` を渡す。
- ユーザー行をロックしてから当日行を読み直すと、並行実行が同じ候補を選んでも、先に成功した実行のコミットを後続が確認できる。ロックはユーザー単位で、宛先は1件、件数も少ないためSMTP送信中まで保持する。SMTPの通信全体は15秒を上限とする。
- SMTPが受け付けた後に記録するので、送信失敗は未記録のまま次の実行で再試行できる。SMTPの受け付けは最終到達の保証ではない。受け付け後にINSERTやCOMMITが失敗し、行が残らなければ同日にもう一度届くことがある。ログで再送の可能性を知らせる。送信前に当日行を予約すると送信失敗も済んだ扱いになるため、予約はしない。
- PR #94のログ時代の当日行も同じ主キーで重複を防ぐ。切り替え前に当日行ができていれば、そのユーザーのSMTP送信は翌JST日付からになる。既存の列名 `logged_at` には通知判定に渡された時刻を保存する。
- メールへのリンクはフロントURLと同じ `CORS_ORIGIN` を使う。未設定時は `http://localhost:5173`。

### Mailpitで確認する

SMTPは1025、受信箱のWeb UIは8025を使う。[MailpitのDocker設定](https://mailpit.axllent.org/docs/install/docker/)。

1. `docker compose up -d mailpit` で起動する。`.env.example` のSMTP設定例を有効にし、APIをホストで動かす場合は `SMTP_HOST=localhost`、Compose内なら `SMTP_HOST=mailpit` を指定する。ポートは `1025`、認証情報は空にする。ホストだけを設定した場合の既定ポートは `587`。
2. 期限到来の復習があり、当日分が未記録のテストデータで、08:00 JST以降にAPIを起動する。昼の起動でも確認できる。
3. `http://localhost:8025` で、宛先が設定した1件であることと、本文の件数・リンクを確認する。同じJST日にAPIを再起動しても通数が増えないことを確認する。

## 未決

[登録・確認と配信停止](review-notification-email.md)は実装済み。日次通知は開発用の設定宛先1件へ送る。確認済み宛先への切り替えと復習停止・削除後の送信抑止は後続。退会時に送信記録まで削除するかは[仕様06](../specs/06-data-lifecycle.md#削除と失効)で未決。
