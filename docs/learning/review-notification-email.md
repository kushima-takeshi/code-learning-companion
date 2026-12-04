# 復習通知メールの登録と確認

契約は[仕様04](../specs/04-review.md#通知)。

## 何のためか

復習通知を受け取るメールアドレスを本人が登録し、その受信箱で確認リンクを開いて宛先を確定する。たとえば `old@example.com` を確認済みの人が `new@example.com` を登録すると、古い宛先は確認済みのまま、新しい宛先に確認メールが届く。リンクを開くと、新しい宛先と登録時の同意時刻が確認済み側へ移る。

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

## 呼び出しの流れ

1. `cmd/server/main.go:main` → `learningrecord/handler_web.go:RegisterWebRoutes`。状態取得と登録にはWebセッション認証・オリジン保護を適用する。受信箱から開く確認リンク用GETは公開ルートに置く。
2. `learningrecord/handler_notification_email.go:getNotificationEmail` → `learningrecord/review_notification_email.go:Service.getNotificationEmail`。SQLで本人の行を読む。未登録は `{}`。確認待ちの宛先・期限と、確認済みの宛先・確認時刻・同意時刻を、値がある場合に返す。
3. `learningrecord/handler_notification_email.go:registerNotificationEmail` → `learningrecord/review_notification_email.go:Service.registerNotificationEmail`。JSONと単一の宛先を検証し、SQLで本人の行を用意してロックする。確認済みと同じ宛先なら、確認待ちの列があれば消してコミットし、状態を返す。新規登録・宛先変更・確認待ちの再登録では `auth/token.go:NewSessionToken` でトークンを発行し、確認待ちの宛先・ハッシュ・期限・同意時刻を更新する。
4. `learningrecord/review_notification_email.go:Service.registerNotificationEmail` → `learningrecord/review_notification_smtp.go:SMTPMailSender.Send`。確認待ちの宛先へリンクを送り、SMTPの受け付け後にコミットする。設定不足なら503 `notification_email_unconfigured`、送信失敗なら502 `notification_email_send_failed` を返す。
5. `learningrecord/handler_notification_email.go:confirmNotificationEmail` → `learningrecord/review_notification_email.go:Service.confirmNotificationEmail` → `auth/token.go:HashToken`。SQLでハッシュが一致する行をロックし、サービスの時計で期限を確認する。期限内なら確認済み側を更新し、確認待ちの列を消してコミットする。ハンドラは `CORS_ORIGIN` に `notification_email` を付けて302で戻す。値は成功が `verified`、無効なトークンが `invalid`、内部エラーが `error`。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| ハンドラの `getNotificationEmail` | 状態をJSONで返す | Webセッションの本人ID | 200と状態、またはエラー | なし |
| `Service.getNotificationEmail` | 本人の宛先情報を読む | 本人ID | 宛先情報またはエラー | なし |
| ハンドラの `registerNotificationEmail` | 登録入力を検証する | 本人ID、JSON、送信設定 | 200と状態、またはエラー | サービスへ登録を依頼 |
| `Service.registerNotificationEmail` | 宛先を登録するか、確認済みの宛先に戻る | 本人ID、宛先、時計、送信設定 | 宛先情報またはエラー | 本人の確認待ちを更新または取り消す。登録時はSMTP送信 |
| ハンドラの `confirmNotificationEmail` | 確認結果をアプリへ返す | リンクのトークン、アプリのオリジン | 302と `verified`・`invalid`・`error` のいずれか。HEADは405 | サービスへ確認を依頼 |
| `Service.confirmNotificationEmail` | 有効なリンクを一度だけ確定する | トークン、時計 | 成功は `true, nil`、無効は `false, nil`、内部エラーは `false` とエラー | 成功時に本人の確認済み・確認待ちを更新 |

## なぜそうしたか

- 新しいアドレスを開けると確かめてから古い宛先を置き換える。日次送信が確認済み宛先を参照するようになった後も、変更時の確認忘れで通知先が消えずに済む。確認時には確認待ちの同意時刻を引き継ぎ、クリックの時刻を確認時刻に記録する。
- 確認済みの宛先を再登録する操作で、未完了の宛先変更を取り消せる。確認待ちのトークンも消すので、後からそのリンクを開いても宛先は切り替わらない。
- リンクは `{API公開URL}/web/notification-email/confirm?token=…` を指す。確認を処理するAPIとアプリのオリジンが異なるため、APIで確定してからOAuthと同じアプリの `CORS_ORIGIN` へ戻す。既定は `http://localhost:5173`。リダイレクトには結果だけを含め、確認応答の `Referrer-Policy` を `no-referrer` にする。
- 公開APIのURLは任意設定の `API_PUBLIC_URL` が優先。省略時は `GITHUB_CALLBACK_URL` のスキームとホスト（ポートを含む）を使い、パスは取り除く。プロキシやVite経由の登録リクエストのHostに依存せず、既存の公開APIへリンクできる。明示したURLにはパスを含められる。
- メールには32バイトの乱数をhex化したトークンを載せ、DBには32バイトのSHA-256だけを置く。DBを読まれても、そのハッシュを確認リンクにそのまま使えない。部分ユニーク索引で確認待ちのハッシュを一意にする。
- 登録と確認は同じ宛先行をロックする。確認はロックを取った後に期限を調べ、確認済みへの移動とハッシュの削除を同時に確定するので、同じリンクを並行して開いても成功は1回になる。SMTPが失敗したときはロールバックし、失敗した送信のリンクを無効にし、以前の確認待ちがあれば保つ。
- 確認処理で内部エラーが起きたらコミットせず、トークンを残す。期限内で確認待ちが残っていれば、復旧後に同じリンクで再試行できる。
- SMTPを受け付けてから登録をコミットする。受け付け後にコミットできなければ、メールが届いてもそのリンクでは確認できない。再登録で新しいリンクを送れる。
- 接続・STARTTLS・認証・MIMEは日次送信と共通。確認メールの送信にはSMTPホストと送信元を使う。日次送信は `SMTPReviewMailSender.Send` で設定した1件と一致する場合だけ共通処理へ進む。

## 未決

- ①-bの[設定画面](notification-email-settings.md)はこのブランチで実装した。ホームで登録・再送と確認結果を表示する。専用の `/settings` への移動は設定項目が増えてから行う。
- ②の配信停止と、③の確認済み宛先への切り替え・復習停止や削除後の送信抑止が残る。日次通知は[開発用の設定1件](review-notification-log.md)へ送る。
- 通知時刻は08:00 JST固定。計画にあるタイムゾーン・通知時刻の設定は未対応。
- 退会時に復習通知の送信記録まで消すかは[仕様06](../specs/06-data-lifecycle.md#削除と失効)で未決。
