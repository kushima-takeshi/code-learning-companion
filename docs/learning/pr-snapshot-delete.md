# 取り込んだ公開PRの削除

契約は [仕様06](../specs/06-data-lifecycle.md#取り込んだ公開prの削除2026-12-29)。画面の配置は [仮の画面イメージ](../mockups/pr-snapshot-delete-ui.png)。画面そのものは未実装。用語は [取り込み済みPRの削除](glossary.md#取り込み済みprの削除)。

## 何のためか

ログインした本人が、間違えて取り込んだ公開PRや、秘密の情報が混ざった会話ファイルを、アカウントごと消さずに1件片付けられるようにする。たとえば同じ公開PRを2回取り込んでいても、選んだスナップショットだけが消え、もう1件と学習記録は残る。他人のPRは消えない。確認してから呼ぶ画面は次のPR。このAPIは、確認済みの削除を実行する。

具体例: Aさんが同じPR URLのスナップショットを2件持ち、会話ファイルが1件付いている。Bさんもスナップショットを持つ。Aさんが1件目を消すと、1件目の行・会話・Storageのファイルだけが消え、2件目とAさんの学習記録とBさんのスナップショットは残る。

## 状態の流れ

```mermaid
stateDiagram-v2
    state "スナップショットがある" as Present
    state "行が無い" as Gone
    [*] --> Present: 公開PRを取り込む
    Present --> Gone: Storageを消してから行を消す
    Present --> Present: Storage失敗は行を残して500
    Gone --> Gone: 再削除と取得は404
```

画面の確認欄は、この状態に含めない。画面は未実装。

## 呼び出しの流れ

1. `cmd/server/main.go:main` が `primport.NewHandler` を作り、`primport/handler_delete.go:Handler.RegisterDeleteRoute` を呼ぶ。`POST /pr-snapshots/{id}/delete` をセッション認証とオリジン保護の内側に登録する。既存の `POST /pr-snapshots` と `GET /pr-snapshots` はこれまでどおり `RequireAuth` のまま。Bearer の削除ルートは登録しない。
2. 要求は先に `auth/middleware.go:RequireAPIAuth` を通る。Cookie が無い、期限切れ、ユーザー行が無いときは401 `unauthorized`。続けて `CrossOriginProtection` が別オリジンを403 `cross_origin_forbidden` にする。
3. `handler_delete.go:Handler.delete` は本文を読まない。パスのIDがUUIDでなければ400 `invalid_snapshot_id`。本人IDとIDを `delete.go:Service.Delete` へ渡す。
4. `Service.Delete` は Read Committed のトランザクションを始める。`delete.go:lockAndCollectSnapshotKeys` が `pr_snapshots` を `id` と `user_id` で `FOR UPDATE` する。0件なら `ErrSnapshotNotFound`。ハンドラは404 `snapshot_not_found` にする。
5. ロックできたあと、5つのキー、`changed_files` の `content_key`、そのスナップショットの `conversation_uploads.object_key` を集める。空文字と重複は捨てる。JSON が壊れていれば Storage も行も消さず500。
6. `delete.go:Service.deleteObjects` が集めたキーを1件ずつ `storage/s3.go:Storage.Delete` する。Storage が無い、または1件でも失敗したときは、残りのキーも試し、行は残して500 `internal_error` を返す。失敗したキーは、スナップショットID付きで1件ずつログに残す。
7. Storage が全部成功したあと、同じトランザクションで `DELETE FROM pr_snapshots` する。`conversation_uploads` は [000003](../../backend/migrations/000003_pr_import.up.sql) の `ON DELETE CASCADE` で消える。削除件数が1でなければ成功にせず404。
8. コミット後、ハンドラは204 No Content を返す。`Cache-Control: no-store` はルート登録時に付ける。DB障害は500。このとき行は残る。500の原因はスナップショットID付きでログに残す。204・400・401・403・404ではログを出さない。
9. アカウント削除は `account/service.go:Service.DeleteAccount` が `users` 行を `FOR UPDATE` し、CASCADE でスナップショットを消す。この削除はユーザー行をロックしない。先に確定した方が行を消し、後着は行が無ければ404、セッションも消えていれば401になる。

消えるのは選んだ `pr_snapshots` の行と、その行に付いた `conversation_uploads`、対応する Storage オブジェクト。`learning_records` は消えない。

応答の分け方は次のとおり。

| 条件 | HTTP | 本文の `error` | DB |
|---|---|---|---|
| 成功 | 204 | なし | 選んだ行と会話が消える |
| 未ログイン | 401 | `unauthorized` | 変えない |
| 別オリジン | 403 | `cross_origin_forbidden` | 変えない |
| 不正なID | 400 | `invalid_snapshot_id` | 変えない |
| 無い、他人、削除済み | 404 | `snapshot_not_found` | 変えない |
| Storage 未設定、Storage 失敗、DB障害 | 500 | `internal_error` | 行を残す |

同時実行の例: 同じスナップショットへの削除が2つ来ると、先に行をロックした方が Storage と行を消して204になる。後着はロックが外れたあと行が無く、404になる。アカウント削除が先に `users` を消すと、待っていたスナップショット削除は行が無い。スナップショット削除が先に行を消すと、アカウント削除の CASCADE はその行を対象にしない。

Storage キーの例: スナップショットが `a/body.md` などを持ち、変更ファイル本文が `a/contents/0.txt`、会話が `a/conversation.md` なら、この7キーをロック中に消してから行を消す。同じPRの別取り込みのキーは集めない。1件の Delete が失敗しても残りのキーは試し、応答は500。行は残る。

確認のテストは `backend/internal/primport/delete_integration_test.go` にある。成功時に対象の行・会話・全キーが消えること、他ユーザーのPR・同じPRの別取り込み・学習記録が残ること、Storage 失敗で行が残り500になり再試行で204になること、すでに無いオブジェクトでも再試行が成功すること、DB削除の失敗後の再試行、401・403・400・404、二重削除、同時削除、アカウント削除との重なりを見る。MinIO 実体で、無いオブジェクトがあっても再試行が成功することは `PRIMPORT_TEST_S3_ENDPOINT` があるときだけ見る。CI の backend ジョブはこの変数を付けない。

`LEARNINGRECORD_TEST_DATABASE_URL` が無いときは、実DBのテストはスキップする。CI の backend ジョブはこの環境変数を渡す。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `Handler.RegisterDeleteRoute` | 削除APIをセッションとオリジン保護の内側へ置く | mux、認証、許可オリジン | 登録エラーまたは `nil` | ルート |
| `Handler.delete` | UUIDを検証して削除を依頼する | 本人ID、パスのID | 204、または400・404・500 | サービスを通じてスナップショット |
| `Service.Delete` | 本人の行をロックし、Storageのあと行を消す | 本人ID、スナップショットID | `nil`、`ErrSnapshotNotFound`、またはエラー | `pr_snapshots`。会話は CASCADE。Storage |
| `lockAndCollectSnapshotKeys` | 所有者条件でロックし、キーを集める | トランザクション、本人ID、スナップショットID | キー一覧、`ErrSnapshotNotFound`、またはエラー | なし |
| `Service.deleteObjects` | ロック中にオブジェクトを消す | スナップショットID、キー一覧 | `nil`、または `ErrStorageUnavailable` | Storage。失敗時も行は消さない。失敗はログへ出す |
| `Storage.Delete` | 1キーのオブジェクトを消す | キー | 成功またはエラー | バケット上のオブジェクト |

## なぜそうしたか

- `POST` にした。既存の Web 書き込みと CORS の `GET, POST, OPTIONS` に揃えるため。パスは既存の `/pr-snapshots` に揃える。成功は、本文の要らない記録削除と同じ204。
- セッションとオリジン保護を通す。接続トークンでは消せない。Bearer だけの呼び出しは401になる。本文を読まないので、余分なJSONがあっても無視する。
- 他人のスナップショットと存在しないIDと二重削除は、同じ404 `snapshot_not_found`。行の有無を応答で分けない。取得APIと同じコードにする。
- Storage を DB より先に消す。アカウント削除は逆で、Storage 失敗でも204にする。退会後は再試行できないが、今回はログインしたまま再試行できる。履歴から消えたのに会話ファイルが残る状態を避ける。失敗時は一部のファイルだけ消えた行が履歴に残る。
- ユーザー行はロックしない。アカウント削除が `users` を先にロックし、この削除がスナップショットのあとユーザー行をロックするとデッドロックし得る。スナップショット行だけの `FOR UPDATE` で、同じ行の同時削除は直列になる。隔離水準は Read Committed。待ったあとは相手のコミットを見る。
- キー収集はアカウント削除の関数と分けた。集めるキーは同じ種類だが、対象は本人の全件ではなく選んだ1件。アカウント削除の「DBを先に消す」挙動は変えない。
- `changed_files` が壊れていれば消さない。キーを読めないまま消すと、本文の場所が分からなくなる。
- すでに無いオブジェクトは成功にする。DB が最後に失敗したあとの再試行で、消したファイルが無いことを失敗にしない。
- 1件の Storage 削除が失敗しても、残りのキーは続けて消す。最初の失敗で止めても再試行はできるが、止めると、まだ消せる本文や会話が再試行まで残る。
- 500の原因はログに残す。応答は `internal_error` のままなので、Storage 失敗か DB 失敗かはログで見分ける。会話や本文、トークン、Cookie は出さない。

ロックと削除の SQL は次のとおり。

```sql
SELECT body_key, diff_key, files_key, commits_key, review_comments_key, changed_files
FROM pr_snapshots
WHERE id = $1 AND user_id = $2
FOR UPDATE;

SELECT object_key FROM conversation_uploads
WHERE pr_snapshot_id = $1 AND user_id = $2;

DELETE FROM pr_snapshots WHERE id = $1 AND user_id = $2;
```

`changed_files` は JSON 配列で、要素の `content_key` が空でなければ一覧へ足す。会話が無いスナップショットでは、会話の SELECT は0件で終わる。

main への登録は、既存の取得ルートの直後。

```go
importHandler.RegisterDeleteRoute(mux, authHandler.RequireAPIAuth, cfg.CORSOrigin)
```

## 未決

ホームの取り込み履歴に削除ボタンと確認欄を出す画面は次のPR。文字入力の確認は付けない。累積容量・頻度制限、Storage の孤立オブジェクト回収、PRと学習記録を関連付けたときの削除範囲は別枠。アカウント削除の Storage の扱いは [アカウント削除](account-delete.md) のまま変えない。
