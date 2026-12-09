# 復習通知メールの設定画面

API契約は[仕様04](../specs/04-review.md#通知)。画面の配置と表示例は[登録・確認の仮画面](../mockups/notification-email-settings.png)と[配信停止の仮画面](../mockups/notification-email-unsubscribe.png)。

## 何のためか

ログインした本人が、ホームの「復習通知のメール」でアドレスを登録し、確認待ちや確認済みの状態を見られるようにする。たとえば `new@example.com` を入力し、通知を受け取ることに同意して送ると、その宛先に確認メールが届く。確認リンクから戻ると、ログイン済みなら設定欄、未ログインなら通常のGitHubログインリンクとともに同じ結果を表示する。追加のログイン案内は出さない。

確認済み宛先がある人は、同じ欄のスイッチで日次メールの配信を停止・再開できる。

## 状態の流れ

```mermaid
stateDiagram-v2
    state "未登録・確認待ち・期限切れ・確認済み" as Ready
    state "GitHubログイン" as Login
    [*] --> 取得中: ログイン後のホーム
    取得中 --> Ready: GET成功
    取得中 --> 取得失敗: 401以外の失敗
    取得中 --> Login: 401
    Ready --> 送信中: アドレスを入力し同意して送信
    送信中 --> Ready: POST成功。返された状態を表示
    送信中 --> Ready: 401以外の失敗。元の状態と入力を保持
    送信中 --> Login: 401
    Ready --> 取得中: 確認リンクのリダイレクトでホームを開く
```

確認済みを保持したまま別のアドレスが確認待ちになる場合は、両方を表示する。確認待ちの期限は端末のローカル日時で表示する。期限が端末時計より前なら「確認待ちの期限が切れました。もう一度送ってください」と表示し、アドレスは再送用に入力欄に残す。リンクから戻ったときの案内はURLの結果から、登録状態はGETの応答から表示する。

確認済み宛先があるときだけスイッチを表示する。応答に `unsubscribed_at` があればオフで「配信を停止しています」、値がなければオンで「復習通知を受け取る」と表示する。停止中でも確認待ちがあれば併記する。

```mermaid
stateDiagram-v2
    state "現在のスイッチ表示" as Ready
    state "スイッチを無効にして応答待ち" as Switching
    Ready --> Switching: クリック
    Switching --> Ready: 200。応答の状態で表示を更新
    Switching --> Ready: 失敗。元の表示を保持してエラーを表示
    Switching --> ログイン: 401
```

## 呼び出しの流れ

1. `App.tsx:App` → `App.tsx:HomeNotificationEmail` → `learning/NotificationEmailSection.tsx:NotificationEmailSection`。ログイン後のホームで「AIツールの接続」の下に表示する。
2. `learning/NotificationEmailSection.tsx:loadNotificationEmail` → `api/notificationEmail.ts:getNotificationEmail` → `learningrecord/handler_notification_email.go:getNotificationEmail` → `learningrecord/review_notification_email.go:Service.getNotificationEmail`。Cookie付きで `GET /web/notification-email` を呼び、SQLで本人の確認済み・確認待ちの状態を読む。
3. `learning/NotificationEmailSection.tsx:handleSubmit` → `api/notificationEmail.ts:registerNotificationEmail` → `learningrecord/handler_notification_email.go:registerNotificationEmail` → `learningrecord/review_notification_email.go:Service.registerNotificationEmail`。同意チェックを入れて送ると、Cookie付きの `POST /web/notification-email` に `{"email":"…"}` を渡す。サービスはSQLで本人の確認待ちを更新し、確認メール送信後に確定する。確認済みと同じアドレスを送ったときは、確認待ちがあれば取り消す。GET・POSTの401は `App.tsx:handleSessionExpired` を呼ぶ。
4. `learningrecord/handler_notification_email.go:confirmNotificationEmail` → `learningrecord/review_notification_email.go:Service.confirmNotificationEmail`。SQLで確認トークンの行を読み、有効なら確認待ちを確認済みに移す。APIの302で `/?notification_email=…` に戻ると、`App.tsx:App` が初回に値を読み、認証が確定してホームを表示したあとにそのパラメータを外す。結果の文言は `learning/NotificationEmailSection.tsx:NotificationEmailConfirmationMessage` を共有する。サーバー側の詳細は[登録・確認APIのノート](review-notification-email.md)。
5. `learning/NotificationEmailSection.tsx:handleSwitch` → `api/notificationEmail.ts:setNotificationEmailUnsubscribed` → `learningrecord/handler_notification_email.go:setNotificationEmailUnsubscribed` → `learningrecord/review_notification_email.go:Service.setNotificationEmailUnsubscribed`。Cookie付きのPOSTで、停止は `{"unsubscribed":true}`、再開は `{"unsubscribed":false}` を送る。登録と同じ状態の形式で表示を更新する。401なら `App.tsx:handleSessionExpired` を呼ぶ。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `App` | ホームで確認リンクの結果を表示する | URL、ログイン状態 | ホーム | URLの `notification_email` |
| `getNotificationEmail` | 登録状態を読む | 中断シグナル | 状態、401なら `null`、その他の失敗ならエラー | なし |
| `loadNotificationEmail` | 登録状態を画面に反映する | GETの応答 | なし | 表示状態と入力欄、401時のログイン状態 |
| `registerNotificationEmail` | アドレスを登録し、更新後の状態を読む | アドレス、中断シグナル | 状態、401なら `null`、その他の失敗ならエラー | APIを通じて本人の登録状態 |
| `handleSubmit` | 同意を確認して登録し、応答を反映する | フォームの送信、入力・同意の値 | なし | 表示状態とフォーム、401時のログイン状態 |
| `setNotificationEmailUnsubscribed` | 日次配信を切り替える | 停止するかを表す真偽値、中断シグナル | 状態、401なら `null`、その他の失敗ならエラー | APIを通じて本人の配信状態 |
| `handleSwitch` | 切り替えの応答を反映する | スイッチ操作、現在の状態 | なし | 配信状態と切り替えエラー、401時のログイン状態 |

## なぜそうしたか

- 確認リンクはホームへ戻る。ログイン済みなら登録・再送・確認結果を同じ欄で扱う。設定項目が増えたら専用の `/settings` へ移す。
- `history.replaceState` で履歴を増やさずに `notification_email` だけを外す。不明な値もURLから外し、案内は出さない。他のクエリやフラグメントは保持する。表示中の結果はホームを開いている間保持し、再読み込みすると消える。
- 確認待ちのアドレスは入力欄に入れて、同じアドレスへの再送と別のアドレスへの変更を同じフォームで扱う。同意チェックは初期表示と送信成功後に外す。送信失敗時は入力を保つ。
- POSTが成功し、応答に期限内の確認待ちがある場合に確認メールの案内を出す。確認済みの宛先を再登録して確認待ちが消えた場合は、確認済みだけを出す。再送の失敗時は元の登録状態と入力を保ち、送信結果の案内には失敗を表示する。
- アドレスの入力・同意チェックとスイッチの状態は独立する。登録と切り替えのPOSTはどちらも宛先と配信の状態全体を返すため、更新の応答を古い状態で上書きしないよう同時には送らない。スイッチの応答はアドレス入力や同意チェックを変えない。
- 失敗したら直前のスイッチ表示を保持し、エラーを読み上げられるようにする。画面を離れたらリクエストを中断し、その応答で表示やセッションを更新しない。

## 未決

- 日次通知は本人の確認済みアドレスに送り、08:00 JST固定。終了した復習は[日次通知の候補件数](review-notification-log.md)から外れる。
- リンクを開いた時点の期限切れを `expired` として区別するかは後続で検討する。
