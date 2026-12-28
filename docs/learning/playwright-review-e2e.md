# Playwrightで復習の終了・再開、学習記録の削除、アカウント削除を確認する

契約は[仕様04](../specs/04-review.md#画面停止再開)と[仕様06](../specs/06-data-lifecycle.md#学習記録の削除画面2026-12-20)、[アカウント削除画面](../specs/06-data-lifecycle.md#アカウント削除画面2026-12-22)。画面の振る舞いそのものは[復習の終了・再開](review-end.md)、[学習記録の削除](learning-record-delete.md)、[アカウント削除の画面](account-delete-screen.md)。

## 何のためか

詳細画面の「復習を終える」と「再開する」、学習記録の削除、およびホーム最下部のアカウント削除を、PostgreSQL・Go・Viteの実スタックに対してブラウザで一度通す。終了・再開の記録は4日前に保存したことにする。段階1の期限（72時間）は過ぎていて、段階2（336時間）より前なので、開いたときは「復習 1回目」と結果ボタンと依頼文コピーが出る。終了すると見出しが「終了」になり、結果ボタンとコピーは隠れて「再開する」だけになる。再読み込みしても残る。「再開する」を押すと、終了前と同じ見出しと `due_at` に戻る。削除用の記録は別件で、終了・再開のデータを消さない。削除では確認欄にテーマと保存日時が出て、キャンセルで戻り、もう一度削除すると一覧へ戻って完了通知が出て、消した記録の詳細は「学習記録が見つかりませんでした」になる。アカウント削除は別ユーザーで、ホーム最下部へスクロールして確認欄を開き、`github_login` を入力して削除すると、未ログインのホームに「アカウントを削除しました」が出て、そのユーザーの行がDBから消える。終了・再開のユーザーは残る。

サーバーに試験用のログイン口は足さない。GitHub OAuthの代わりに、テストが `users` と `sessions` と `learning_records` へ行を入れ、ブラウザには本番と同じ `session` Cookieを載せる。認証の判定は `backend/internal/auth/middleware.go` の `requireAuth` のまま。

## 状態の流れ

アプリの終了・再開の状態は[復習の終了・再開](review-end.md)と同じ。このテストの手順は次のとおり。

```mermaid
stateDiagram-v2
    state "継続中（復習を終える）" as Active
    state "終了（再開する）" as Ended
    [*] --> Active: 期限前の記録を詳細で開く
    Active --> Ended: 「復習を終える」
    Ended --> Ended: 再読み込みしても終了のまま
    Ended --> Active: 「再開する」
    Active --> Active: 再読み込みしても継続中のまま
```

## 呼び出しの流れ

手元では、先に PostgreSQL・MinIO・Goサーバーを起動する。Goは起動時にS3のバケットを確認するので、MinIOが要る。`frontend` で `npm run e2e` を実行すると、PlaywrightがViteを起動する。5173番は空いていること。

```sh
docker compose up -d postgres minio
cd backend && go run ./cmd/server
cd frontend && npm run e2e
```

`DATABASE_URL` の既定は `postgres://clc:clc@localhost:5432/clc?sslmode=disable`。APIの既定は `http://localhost:8080`、画面の既定は `http://localhost:5173`。サーバーの `CORS_ORIGIN` は画面のオリジンと揃える。動画は `frontend/test-results/`、HTMLレポートは `frontend/playwright-report/`。どちらもgitignoreする。ブラウザを表示して見るときは `npm run e2e:headed`、操作しながら見るときは `npm run e2e:ui`。

1. `frontend/e2e/global-setup.ts:globalSetup` が `GET /health` を確認し、`frontend/e2e/seed.ts:seedE2EUser` でユーザー・セッション・学習記録を入れる。続けて `GET /auth/me` と詳細APIで、そのセッションが通ることを確認する。
2. Playwrightが `npm run dev` でViteを起動する。`VITE_API_URL` はGo APIを指す。
3. `frontend/e2e/review-end.spec.ts` と `frontend/e2e/learning-record-delete.spec.ts` がCookie `session` をAPIのホストへ載せ、それぞれの `/learning-records/{id}` を開く。`frontend/e2e/account-delete.spec.ts` は退会用ユーザーのCookieを載せ、ホームを開く。
4. 終了・再開の画面は `frontend/src/learning/LearningRecordDetailSection.tsx:handleSetReviewEnded` から `frontend/src/api/learningRecords.ts:setReviewEnded` を呼び、`POST /web/learning-records/{id}/review-end` に `{"ended":true}` または `{"ended":false}` を送る。その先は[復習の終了・再開](review-end.md)と同じ。削除の画面は `handleDelete` から `deleteLearningRecord` を呼び、`POST /web/learning-records/{id}/delete` を送る。その先は[学習記録の削除](learning-record-delete.md)と同じ。退会の画面は `frontend/src/account/AccountDeleteSection.tsx:handleDelete` から `frontend/src/api/account.ts:deleteAccount` を呼び、`POST /web/account/delete` を送る。その先は[アカウント削除](account-delete.md)と同じ。
5. `frontend/e2e/global-teardown.ts:globalTeardown` が `frontend/e2e/seed.ts:deleteE2EUser` で、`github_login` が `e2e-review-end` または `e2e-account-delete` のユーザー、または `github_user_id` が `-900000000108` または `-900000000117` のユーザーを消す。セッションと学習記録は `ON DELETE CASCADE` で消える。退会テストが先に本人行を消していても、この削除は残った行だけを対象にする。

`npm test` は `src/**/*.test.ts` と `src/**/*.test.tsx` だけを実行する。`e2e/*.spec.ts` はVitestに渡さない。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `globalSetup` | APIが生きていることを確認してから試験データを入れる | `DATABASE_URL`、`E2E_API_URL` | `e2e/.state.json` | `users`、`sessions`、`learning_records` |
| `seedE2EUser` | 本番と同じSHA-256でセッションを作り、期限到来の記録、削除用の記録、退会用ユーザーを入れる | DB接続 | Cookieに使うトークン、記録ID | 上の3表。終了・再開の `github_user_id` は `-900000000108`。退会用は `-900000000117`。終了・再開の `created_at` は4日前。削除用は1日前 |
| `deleteE2EUser` | 試験ユーザーだけを消す | ログイン名、またはその `github_user_id` | なし | `users`。セッションと学習記録はCASCADE |
| `globalTeardown` | 試験データと状態ファイルを消す | なし | なし | `deleteE2EUser` と `e2e/.state.json` |

## なぜそうしたか

- このE2Eは、人が画面を手で確認する代わりに Playwright を自動実行し、保存した動画を見て確認する仕組み。その専用の準備なので、Go側に試験用の入口は増やさず `frontend/e2e/seed.ts` のSQLに閉じる。
- `users`・`sessions`・`learning_records` のマイグレーションを変えるときは、同じ作業（PR）で `frontend/e2e/seed.ts` も直す。
- 試験用のログインAPIは足さない。通るセッションは、OAuthコールバックが書くのと同じ `sessions` 行だけ。ハッシュは `backend/internal/auth/token.go` の `HashToken` と同じく、Cookie値のSHA-256。
- SQLは `frontend/e2e/seed.ts` の `seedE2EUser` に置く。Playwrightの準備はNodeで、セッションファイルもそこから書く。Goの別コマンドにすると `HashToken` は共有できるが、起動とトークンの受け渡しが増える。サーバーのコードは変えない。表が変わったら、この関数とこのノートの関数表を直す。対象は `users`（000002）、`sessions`（000002）、`learning_records`（000004）。期限は保存日時から計算するので、`created_at` だけ4日前にする。
- `github_user_id` は終了・再開用を `-900000000108`、退会用を `-900000000117` に固定する。GitHubのユーザーIDは正の整数なので、負の値は実在のアカウントとぶつからない。`MAX+1` は、あとからログインした本物のIDと重なりうる。退会は本人行ごと消すので、終了・再開と学習記録削除のユーザーとは分ける。
- Cookie名は `session`、`HttpOnly`、`SameSite=Lax`。画面の `fetch` は `credentials: "include"` なので、ブラウザがAPIへ送る。
- 消すのはそのログイン名か、その `github_user_id` の行だけ。ほかのユーザーの学習記録には触らない。
- PlaywrightはViteだけ起動する。PostgreSQL・MinIO・Goは普段の開発と同じ起動のままにする。
- 動画は成功時も残す。失敗したときだけだと、通った操作を後から見られない。ビューポートと録画は 1280×900 の等倍にする。既定の縮小だと確認欄が読みにくい。削除の確認欄とアカウント削除の欄は、表示したあと画面内へスクロールしてから止める。アカウント削除は、確認欄を開いた状態、ユーザー名を入れたあと、削除完了の表示でそれぞれ約1.5秒止める。
- CIのワークフローには入れない。ブラウザと実DBのジョブは次のPRで足す。

## 未決

CIへの組み込みは未接続。履歴一覧の「終了」表示は、このE2Eには含めていない。
