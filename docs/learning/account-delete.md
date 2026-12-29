# アカウント削除

契約は [仕様06](../specs/06-data-lifecycle.md#アカウント削除2026-12-21)。画面は [アカウント削除の画面](account-delete-screen.md)。用語は [アカウント削除](glossary.md#アカウント削除)。

## 何のためか

ログインした本人が退会し、アプリに残っている本人データをまとめて消せるようにする。たとえば学習記録、再接続中の接続、確認待ちの通知メール、取り込んだPRがある人が退会すると、それらの行が消え、同じブラウザの `session` Cookie も消える。別の人のデータは残る。同じ GitHub アカウントで入り直すと、以前の記録が無い新しいユーザーになる。確認してから呼ぶのは [アカウント削除の画面](account-delete-screen.md)。APIは、確認済みの退会を実行する。

具体例: Aさんが記録2件、再接続1件、確認待ちメール、PRスナップショット1件を持ち、Bさんも記録を持つ。Aさんが退会すると、Aさんの行だけが消え、Bさんの一覧と接続はそのまま使える。Aさんの旧トークンで保存しようとすると401になる。

## 状態の流れ

```mermaid
stateDiagram-v2
    state "ユーザー行がある" as Present
    state "行が無い" as Gone
    [*] --> Present: GitHubログインで作成
    Present --> Gone: 本人の退会が確定
    Gone --> Gone: 旧セッション・旧トークン・旧確認リンクは使えない
    Gone --> Present: 同じGitHub IDで再ログインすると新しい行
```

再ログイン後の行は、退会前の学習記録や接続を引き継がない。同じ `github_user_id` でも、`users.id` は新しくなる。

## 呼び出しの流れ

1. `cmd/server/main.go:main` が `account.New(database, objectStorage)` と `account.NewHandler` を作り、`account/handler.go:Handler.RegisterRoutes` を呼ぶ。`POST /web/account/delete` をセッション認証とオリジン保護の内側に登録する。Bearer の削除ルートは登録しない。
2. 要求は先に `auth/middleware.go:RequireAPIAuth` を通る。Cookie が無い、期限切れ、ユーザー行が無いときは401 `unauthorized`。続けて `CrossOriginProtection` が別オリジンを403 `cross_origin_forbidden` にする。
3. `handler.go:Handler.delete` は本文を読まない。本人IDだけを `service.go:Service.DeleteAccount` へ渡す。
4. `Service.DeleteAccount` は Read Committed のトランザクションを始める。`SELECT id FROM users WHERE id = $1 FOR UPDATE` で本人行をロックする。0件なら `ErrUnauthorized` を返し、ハンドラは401にする。
5. ロックできたあと、`service.go:collectObjectKeys` が本人の Storage キーを集める。`pr_snapshots` の `body_key` `diff_key` `files_key` `commits_key` `review_comments_key`、`changed_files` 内の `content_key`、`conversation_uploads.object_key`。空文字と重複は捨てる。JSON が壊れていれば削除せず500。
6. 同じトランザクションで `DELETE FROM users WHERE id = $1` する。削除件数が1でなければ成功にせず401。関連行は CASCADE で消える。
7. 再接続履歴があるユーザーでも消せるよう、[000013](../../backend/migrations/000013_connection_reconnections_cascade.up.sql) が次の2制約を `ON DELETE CASCADE` にする。down では `NO ACTION` に戻す。
   - `connection_reconnections_user_id_old_token_id_fkey`
   - `connection_reconnections_user_id_new_token_id_fkey`
8. コミット後、`service.go:Service.deleteObjects` が集めたキーを1件ずつ `storage/s3.go:Storage.Delete` する。Storage が無い、または個別削除が失敗したときはログだけ残し、呼び出し側へは成功を返す。
9. ハンドラは `handler.go:clearSessionCookie` で `session` Cookie を消し、204 No Content を返す。`Cache-Control: no-store` はルート登録時に付ける。Cookie の `Path` `/`、`MaxAge: -1`、`Expires`、`HttpOnly`、`SameSite=Lax` は `auth/handler.go:Handler.Logout` と同じ。
10. DB障害は500 `internal_error`。このとき Cookie は消さない。ユーザー行も残る。
11. 日次通知は `learningrecord/review_notification.go:Service.sendReviewNotification` が同じ `users` 行を `FOR UPDATE` する。退会が先に確定すると、待っていた送信は `sql.ErrNoRows` で送りしない。送信が先にロックしていれば、送信のあとで退会する。
12. 退会後の Bearer 保存・取得は `connectiontoken/authenticate.go:Service.Authenticate` がトークン行を見つけられず401。他端末のセッションは `auth/store.go:Store.FindUserByTokenHash` が失敗して401。確認リンクは `learningrecord/review_notification_email.go:Service.confirmNotificationEmail` が確認待ち行を見つけられず、`notification_email=invalid` へ302する。

消えるテーブルは `users` 自身と、`sessions`、`learning_records`、`learning_record_reviews`、`connection_tokens`、`connection_reconnections`、`review_notification_days`、`review_notification_emails`、`pr_snapshots`、`conversation_uploads`。

応答の分け方は次のとおり。

| 条件 | HTTP | 本文の `error` | DB | Cookie |
|---|---|---|---|---|
| 成功 | 204 | なし | 本人行が消える | 消す |
| 未ログイン、ロック0件 | 401 | `unauthorized` | 変えない | 変えない |
| 別オリジン | 403 | `cross_origin_forbidden` | 変えない | 変えない |
| キー収集や削除のDB障害 | 500 | `internal_error` | ロールバック | 変えない |
| Storage 失敗 | 204 | なし | 削除済みのまま | 消す |

同時実行の例: 通知送信が A さんの `users` 行をロックして SMTP しているあいだ、A さんの退会は待つ。送信が終わってロックが外れると退会が進む。逆に退会が先にロックしてコミットすると、待っていた送信はユーザー行が無く、メールを出さない。

再接続がある場合の例: A さんに旧トークンと置き換え先があり、`connection_reconnections` が両方を参照している。000013 より前は、`users` 削除が `connection_tokens` を CASCADE した時点で、再接続行の外部キーが残り得る。000013 のあと、トークン削除は再接続行も CASCADE するので、退会が外部キー違反にならない。

Storage キーの例: スナップショットが `a/body.md` などを持ち、変更ファイル本文が `a/contents/0.txt`、会話が `a/conversation.md` なら、この7キーをコミット前に覚える。B さんのキーは集めない。コミット後に A さんのキーだけ消す。1件の Delete が失敗しても、残りのキーは続けて試し、応答は204。

確認のテストは `backend/internal/account/integration_test.go` にある。000013 の up/down/up、再接続つき退会、他ユーザー残存、Cookie、S3成功と失敗、退会後の Bearer と他端末セッション、確認リンク、同一 GitHub 再ログイン、未ログイン、別オリジンを見る。通知との直列化は、退会が先なら送らないことと、送信が先にユーザー行をロックしていれば退会が送信完了まで待つことの両方を見る。

テストが見る約束は仕様06の受け入れ条件と同じ。実装の細部、たとえば `updated_at` は見ない。他ユーザーの行が残ること、退会した本人の行が無いこと、応答コードと Cookie とログを見る。

`LEARNINGRECORD_TEST_DATABASE_URL` が無いときは、これらの統合テストはスキップする。CI の backend ジョブはこの環境変数を渡す。MinIO 実体の削除は、この変更の自動テストでは偽の `ObjectStore` で代替する。

画面が無いあいだの手動確認は、セッション Cookie を付けて `POST /web/account/delete` を送り、204 と `Set-Cookie` と、DB から本人行が消えたことを見る。別オリジンなら403、Cookie 無しなら401。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `Handler.RegisterRoutes` | 退会APIをセッションとオリジン保護の内側へ置く | mux、認証、許可オリジン | 登録エラーまたは `nil` | ルート |
| `Handler.delete` | 本人IDで削除し、成功時にCookieを消す | 本人ID | 204、または401・500 | サービスを通じてユーザー。成功時の Cookie |
| `Service.DeleteAccount` | ユーザー行をロックして物理削除する | 本人ID | `nil`、`ErrUnauthorized`、またはDBエラー | `users`。関連行は CASCADE |
| `collectObjectKeys` | 退会前に Storage キーを集める | トランザクション、本人ID | キー一覧またはエラー | なし |
| `Service.deleteObjects` | コミット後にオブジェクトを消す | キー一覧 | なし | Storage。失敗はログ |
| `clearSessionCookie` | ログアウトと同じ属性で Cookie を消す | 応答 | なし | `Set-Cookie` |
| `Storage.Delete` | 1キーのオブジェクトを消す | キー | 成功またはエラー | バケット上のオブジェクト |

## なぜそうしたか

- `POST` にした。既存の Web 書き込みと CORS の `GET, POST, OPTIONS` に揃えるため。成功は本文の要らない記録削除と同じ204。Cookie の消し方だけログアウトに揃える。ログアウト自体は200のまま。
- セッションとオリジン保護を通す。接続トークンでは退会できない。Bearer だけの呼び出しは401になり、`/account/delete` はルートが無い。本文を読まないので、余分なJSONがあっても無視する。
- ユーザー行の `FOR UPDATE` は日次通知送信と同じ。送信中なら退会が待ち、退会が先なら送信は行が無く終わる。隔離水準は Read Committed。待ったあとは相手のコミットを見る。より強い分離だと、待ちが直列化失敗になり500になり得る。
- ロック0件は401にする。セッションも消えているので、未ログインと同じ応答にする。204の冪等にはしない。同時に2つの退会が来ても、後着は401になる。
- 子テーブルを個別に DELETE しない。既存の CASCADE に任せ、消し忘れを減らす。再接続の外部キーだけは、もともと `NO ACTION` だったので 000013 で揃える。揃えないと、ユーザー削除がトークンを先に消したときに外部キー違反になる。
- Storage はコミット後に消す。先にオブジェクトを消してDBが失敗すると、残った行が本文を失う。失敗しても204のままにする。退会後はセッションが無く、同じ要求を再試行できない。孤立オブジェクトの回収は将来対応。
- `review_notification_days` も CASCADE で消す。同じJST日に再登録すると、新しいユーザーとしてその日の通知がもう一度届き得る。送信記録を残して防ぐより、本人データを残さない方を取る。
- PRの変更ファイル本文キーは列に無い。`changed_files` から拾わないと、退会後も本文が Storage に残る。
- 確認リンクは、退会で確認待ち行が消えるので、既存の無効トークンと同じ `notification_email=invalid` にする。内部エラーにはしない。

ロックと削除の SQL は次のとおり。

```sql
SELECT id FROM users WHERE id = $1 FOR UPDATE;
DELETE FROM users WHERE id = $1;
```

キー収集は、削除より前に同じトランザクションで行う。

```sql
SELECT body_key, diff_key, files_key, commits_key, review_comments_key, changed_files
FROM pr_snapshots WHERE user_id = $1;

SELECT object_key FROM conversation_uploads WHERE user_id = $1;
```

`changed_files` は JSON 配列で、要素の `content_key` が空でなければ一覧へ足す。会話が無いユーザーでは、会話の SELECT は0件で終わる。

Cookie を消す属性はログアウトと同じ。

```go
http.SetCookie(w, &http.Cookie{
    Name: "session", Value: "", Path: "/",
    MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode,
})
```

退会APIは `POST /auth/logout` と違い、セッション行を個別に DELETE しない。`users` 削除の CASCADE で `sessions` が消える。そのため、同じ Cookie を持つ他タブも、次の要求で401になる。

000013 の up は制約を落として付け直す。down は同じ名前で `ON DELETE CASCADE` 無しに戻す。制約名は PostgreSQL が 000006 で付けた `connection_reconnections_user_id_old_token_id_fkey` と `connection_reconnections_user_id_new_token_id_fkey`。

main への登録は、学習記録の Web ルートの直後。

```go
account.NewHandler(account.New(database, objectStorage)).RegisterRoutes(
    mux, authHandler.RequireAPIAuth, cfg.CORSOrigin,
)
```

`objectStorage` は起動時にバケット確認済みの `storage.Storage`。テストでは偽の `ObjectStore` か `nil` を渡す。

ログは2種類。Storage が `nil` のときは `account delete: storage is not configured; leftover objects may remain`。個別削除の失敗は `account delete: failed to delete object` にキーとエラーを付ける。どちらも HTTP は204。ユーザーIDはログに出さない。

壊れた `changed_files` は、ユーザー行を消す前にエラーにする。キーを読めないまま消すと、本文の場所が分からなくなる。この失敗は500で、トランザクションはロールバックする。

## 未決

画面の退会確認は [アカウント削除の画面](account-delete-screen.md)。取り込んだ公開PRの1件削除は [取り込んだ公開PRの削除](pr-snapshot-delete.md)。画面は未実装。累積容量・頻度制限、Storage の孤立オブジェクト回収は別枠。同じ `request_id` の再送で学習記録が戻ることの防止は、アカウント削除の対象外。このAPIはセッションがあれば呼べる。Storage を先に消して失敗時に行を残す扱いは、1件削除だけの判断であり、この退会の「DBを先に消し、Storage失敗はログのみで204」は変えない。
