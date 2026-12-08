# 復習通知メールの登録・確認と配信停止

契約は[仕様04](../specs/04-review.md#通知)。

## 何のためか

復習通知を受け取るメールアドレスを本人が登録し、その受信箱で確認リンクを開いて宛先を確定する。たとえば `old@example.com` を確認済みの人が `new@example.com` を登録すると、古い宛先は確認済みのまま、新しい宛先に確認メールが届く。リンクを開くと、新しい宛先と登録時の同意時刻が確認済み側へ移る。日次メールの配信を停止していた場合は、本人が再開するまで停止が続く。

## 状態の流れ

```mermaid
stateDiagram-v2
    state "未登録" as Empty
    state "初回の確認待ち" as Pending
    state "確認済み" as Verified
    state "古い確認済みと新しい確認待ち" as Changing
    [*] --> Empty
    Empty --> Pending: 初回登録と確認メール送信に成功
    Pending --> Pending: 再登録し、以前のリンクを失効
    Pending --> Verified: 期限内のリンクで確認
    Verified --> Changing: 別の宛先を登録し、確認メールを送信
    Verified --> Verified: 同じ宛先の再登録は状態を保持
    Changing --> Changing: 確認待ちを登録し直し、以前のリンクを失効
    Changing --> Verified: 新しい宛先を確認
    Changing --> Verified: 確認済みの宛先を再登録し、確認待ちを取り消す
```

期限は登録時刻の24時間後。期限ちょうど以降のリンク、使用済みのリンク、上書きされたリンクで状態は変わらない。期限切れの確認待ちは次の登録まで保存され、状態取得では期限とともに返る。確認済みと同じ宛先を再登録すると、確認待ちがあれば取り消してリンクを無効にする。確認済みの情報はそのまま返し、確認メールは送らない。送信に失敗した場合は登録前の状態を保つ。

配信状態は、宛先の確認状態とは独立して `review_notification_emails.unsubscribed_at` に保存する。NULLは配信中、時刻がある場合は停止中。確認済み宛先があるときに切り替えられる。

```mermaid
stateDiagram-v2
    state "配信中（NULL）" as Active
    state "停止中（停止時刻あり）" as Stopped
    [*] --> Active
    Active --> Stopped: 停止する
    Stopped --> Stopped: 再登録・確認・停止の再送で時刻を保持
    Stopped --> Active: 再開する
```

## 呼び出しの流れ

1. `cmd/server/main.go:main` → `learningrecord/handler_web.go:RegisterWebRoutes`。状態取得・登録・配信切り替えにはWebセッション認証・オリジン保護を適用する。受信箱から開く確認リンク用GETは公開ルートに置く。
2. `learningrecord/handler_notification_email.go:getNotificationEmail` → `learningrecord/review_notification_email.go:Service.getNotificationEmail`。SQLで本人の行を読む。未登録は `{}`。確認待ちの宛先・期限と、確認済みの宛先・確認時刻・同意時刻、停止時刻を、値がある場合に返す。登録POSTの応答もこの形式を使う。
3. `learningrecord/handler_notification_email.go:registerNotificationEmail` → `learningrecord/review_notification_email.go:Service.registerNotificationEmail`。JSONと単一の宛先を検証し、SQLで本人の行を用意してロックする。確認済みと同じ宛先なら、確認待ちの列があれば消してコミットし、状態を返す。新規登録・宛先変更・確認待ちの再登録では `auth/token.go:NewSessionToken` でトークンを発行し、確認待ちの宛先・ハッシュ・期限・同意時刻を更新する。
4. `learningrecord/review_notification_email.go:Service.registerNotificationEmail` → `learningrecord/review_notification_smtp.go:SMTPMailSender.Send`。確認待ちの宛先へリンクを送り、SMTPの受け付け後にコミットする。設定不足なら503 `notification_email_unconfigured`、送信失敗なら502 `notification_email_send_failed` を返す。
5. `learningrecord/handler_notification_email.go:confirmNotificationEmail` → `learningrecord/review_notification_email.go:Service.confirmNotificationEmail` → `auth/token.go:HashToken`。SQLでハッシュが一致する行をロックし、サービスの時計で期限を確認する。期限内なら確認済み側を更新し、確認待ちの列を消してコミットする。ハンドラは `CORS_ORIGIN` に `notification_email` を付けて302で戻す。値は成功が `verified`、無効なトークンが `invalid`、内部エラーが `error`。
6. `learningrecord/handler_notification_email.go:setNotificationEmailUnsubscribed` → `learningrecord/review_notification_email.go:Service.setNotificationEmailUnsubscribed`。`POST /web/notification-email/unsubscribe` の必須の真偽値を受け取り、SQLで `users`、`review_notification_emails` の順に本人の行をロックする。確認済み宛先がなければ停止・再開とも409。状態が変わる場合だけ停止時刻と更新時刻を書き換えてコミットし、GETと同じ形式の状態を200で返す。
7. `learningrecord/review_notification.go:Service.listDueReviewNotifications` は、確認済みアドレスがあり停止中でないユーザーだけを日次の候補にする。同ファイルの `Service.sendReviewNotification` は `users`、`review_notification_emails` の順に行をロックし、当日の記録、確認済みアドレス、停止状態を読み直す。確認済みアドレスがない、または停止中ならSMTP送信と日次記録を行わず終了する。再開した日や確認が済んだ日に当日記録がなければ、次の実行で[本人の確認済みアドレス](review-notification-log.md)へ送信できる。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| ハンドラの `getNotificationEmail` | 状態をJSONで返す | Webセッションの本人ID | 200と状態、またはエラー | なし |
| `Service.getNotificationEmail` | 本人の宛先情報を読む | 本人ID | 宛先情報またはエラー | なし |
| ハンドラの `registerNotificationEmail` | 登録入力を検証する | 本人ID、JSON、送信設定 | 200と状態、またはエラー | サービスへ登録を依頼 |
| `Service.registerNotificationEmail` | 宛先を登録するか、確認済みの宛先に戻る | 本人ID、宛先、時計、送信設定 | 宛先情報またはエラー | 本人の確認待ちを更新または取り消す。登録時はSMTP送信 |
| ハンドラの `confirmNotificationEmail` | 確認結果をアプリへ返す | リンクのトークン、アプリのオリジン | 302と `verified`・`invalid`・`error` のいずれか。HEADは405 | サービスへ確認を依頼 |
| `Service.confirmNotificationEmail` | 有効なリンクを一度だけ確定する | トークン、時計 | 成功は `true, nil`、無効は `false, nil`、内部エラーは `false` とエラー | 成功時に本人の確認済み・確認待ちを更新 |
| ハンドラの `setNotificationEmailUnsubscribed` | 切り替えの入力を検証する | 本人ID、`unsubscribed` の真偽値 | 200と状態、またはエラー | サービスへ切り替えを依頼 |
| `Service.setNotificationEmailUnsubscribed` | 本人の日次配信を停止・再開する | 本人ID、真偽値、時計 | 更新後の状態、またはエラー | 変更時の `unsubscribed_at` と `updated_at` |

## なぜそうしたか

- 新しいアドレスを開けると確かめてから古い宛先を置き換える。日次送信が確認済み宛先を参照するようになった後も、変更時の確認忘れで通知先が消えずに済む。確認時には確認待ちの同意時刻を引き継ぎ、クリックの時刻を確認時刻に記録する。
- 確認済みの宛先を再登録する操作で、未完了の宛先変更を取り消せる。確認待ちのトークンも消すので、後からそのリンクを開いても宛先は切り替わらない。
- リンクは `{API公開URL}/web/notification-email/confirm?token=…` を指す。確認を処理するAPIとアプリのオリジンが異なるため、APIで確定してからOAuthと同じアプリの `CORS_ORIGIN` へ戻す。既定は `http://localhost:5173`。リダイレクトには結果だけを含め、確認応答の `Referrer-Policy` を `no-referrer` にする。
- 公開APIのURLは任意設定の `API_PUBLIC_URL` が優先。省略時は `GITHUB_CALLBACK_URL` のスキームとホスト（ポートを含む）を使い、パスは取り除く。プロキシやVite経由の登録リクエストのHostに依存せず、既存の公開APIへリンクできる。明示したURLにはパスを含められる。
- メールには32バイトの乱数をhex化したトークンを載せ、DBには32バイトのSHA-256だけを置く。DBを読まれても、そのハッシュを確認リンクにそのまま使えない。部分ユニーク索引で確認待ちのハッシュを一意にする。
- 登録と確認は同じ宛先行をロックする。確認はロックを取った後に期限を調べ、確認済みへの移動とハッシュの削除を同時に確定するので、同じリンクを並行して開いても成功は1回になる。SMTPが失敗したときはロールバックし、失敗した送信のリンクを無効にし、以前の確認待ちがあれば保つ。
- 確認処理で内部エラーが起きたらコミットせず、トークンを残す。期限内で確認待ちが残っていれば、復旧後に同じリンクで再試行できる。
- SMTPを受け付けてから登録をコミットする。受け付け後にコミットできなければ、メールが届いてもそのリンクでは確認できない。再登録で新しいリンクを送れる。
- 接続・STARTTLS・認証・MIMEは日次送信と共通。確認メールの送信にはSMTPホストと送信元を使う。日次送信も同じ `SMTPMailSender.Send` で、単一のアドレスか検証してから送る。
- 日次送信と切り替えが、同じ順（ユーザー行、次に宛先行）でロックする。先に送信が始まれば、停止や確認の処理はその終了を待つ。先に停止や確認が確定すれば、SMTP直前の再読み込みでその結果（見送り、または新しいアドレス）を使う。登録と確認は宛先行をロックした後にユーザー行を取りに行かないため、逆順のロックにならない。待つ長さはSMTPの上限15秒まで。
- 配信の設定を宛先の確認とは別の列に持つ。登録・確認では停止時刻を保持し、切り替えでは確認待ちの宛先・期限・トークンを保持する。既存行はマイグレーション000011の適用時にNULLで始まる。downで列を落とすと、保存済みの停止時刻も失われる。

## 未決

- [設定画面](notification-email-settings.md)はホームに置く。専用の `/settings` への移動は設定項目が増えてから行う。
- 復習停止・削除後の送信抑止は、復習終了と記録削除の機能の後。日次通知は[本人の確認済みアドレス](review-notification-log.md)へ送る。
- 通知時刻は08:00 JST固定。計画にあるタイムゾーン・通知時刻の設定は未対応。
- 退会時に復習通知の送信記録まで消すかは[仕様06](../specs/06-data-lifecycle.md#削除と失効)で未決。
