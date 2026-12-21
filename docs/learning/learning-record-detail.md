# 学習記録の詳細画面

API契約は [仕様03](../specs/03-learning-questions.md#アプリ画面用の学習記録api) を参照する。画面の配置は [仮の画面イメージ](../mockups/issue88-detail-review-stage.png) を参照する。

## 何のためか

学習履歴でテーマを選び、保存した問題・回答・解説を見返す。たとえば `owner/repo` の記録を開くと、テーマと保存日時に続き、各問題の回答、ヒント利用、理解度、解説が表示される。回答コードも保存していれば、その問題の中で読める。
同じ画面で現在の復習状態も確認できる。期限前なら「復習 2回目（期限 12月3日）」のように表示し、全段階の保存後は「復習完了」と表示する。継続中で期限が来た記録は [復習結果を保存](review-result-screen.md) したり、[再開用の依頼文をコピー](review-resume-copy.md) したりできる。終了中は「終了」と表示し、問題・回答・解説は引き続き読める。[復習の終了・再開](review-end.md) 問題・回答・解説の下から、確認のあとこの記録を削除できる。[学習記録の削除](learning-record-delete.md)

## 状態の流れ

```mermaid
stateDiagram-v2
    [*] --> ログイン確認: 詳細URLを開く
    ログイン確認 --> GitHubログイン: 未ログイン
    ログイン確認 --> 取得中: ログイン済み
    一覧 --> 取得中: テーマのリンク
    取得中 --> 詳細: 200
    取得中 --> GitHubログイン: 401
    取得中 --> 対象なし: 404
    取得中 --> 取得失敗: 400・500・通信失敗など
    取得中 --> 一覧: 学習履歴へ戻る
    詳細 --> 一覧: 学習履歴へ戻る
    対象なし --> 一覧: 学習履歴へ戻る
    取得失敗 --> 一覧: 学習履歴へ戻る
```

## 呼び出しの流れ

1. `App.tsx:App` → `api/auth.ts:fetchMe`。ログイン済みでパスが `/learning-records/{id}` なら `learning/LearningRecordDetailSection.tsx:LearningRecordDetailSection` を表示する。一覧から開くときは `learning/LearningHistorySection.tsx:LearningHistorySection` のテーマリンク → `App.tsx:handleNavigate` でパスを更新する。
2. `learning/LearningRecordDetailSection.tsx:loadRecord` → `api/learningRecords.ts:getLearningRecord`。パスのIDを使い、WebセッションCookie付きで `GET /web/learning-records/{id}` を呼ぶ。
3. `auth/middleware.go:RequireAPIAuth` → `learningrecord/handler_get.go:getWeb`。共有の `getRecord` で本人の記録を読み、`learningrecord/review.go:getReviewStatus` で同じ記録の復習状態を取得する。サーバー処理とSQLは [Webセッションで学習記録を読む](web-learning-records.md) を参照する。
4. `learning/LearningRecordDetailSection.tsx:loadRecord` が取得結果を画面へ反映する。`learning/LearningRecordDetailSection.tsx:reviewHeading` は詳細の `review` から復習欄の見出しを作る。401なら `App.tsx:handleSessionExpired` で既存のGitHubログイン表示に戻る。

## 関数ごとの表

| 関数 | 目的 | 入力 | 出力 | 更新するもの |
|---|---|---|---|---|
| `handleNavigate` | 一覧と詳細の間を移動する | リンクのクリック | なし | URL、表示する画面 |
| `getLearningRecord` | Webセッションで1件を読む | パスのID、中断シグナル | 記録と復習状態、401なら `null`、404なら `"not-found"`、その他はエラー | なし |
| `loadRecord` | 詳細の取得結果を反映する | パスのID | なし | 読み込み状態、401時のログイン状態 |
| `LearningRecordDetailSection` | 記録の本文、復習状態、取得状態を表示する | パスのID、遷移・セッション切れの処理 | 詳細画面 | なし |
| `reviewHeading` | 現在の復習状態の見出しを作る | 詳細の `review` | 段階、段階と期限日、「復習完了」、「終了」 | なし |

## なぜそうしたか

- クリック時は History API でパスを変える。通常のリンクなので別タブでも開ける。Vite 開発サーバーでは直接開いてもアプリが起動し、ブラウザーの戻る・進むでは `popstate` で表示を合わせる。
- 画面を離れたときやIDが切り替わったときは取得を中断し、遅れて届いた結果は反映しない。「学習履歴へ戻る」は `/` へ移動し、一覧を最初のページから取得する。
- 対象が存在しないときも他人の記録のときも、404では「学習記録が見つかりませんでした」と表示する。
- 不正IDの400 `invalid_record_id` は、一覧と同じエラー処理に沿って「学習記録を取得できませんでした」と表示する。共通の失敗からは一覧へ戻って開き直せる。
- リポジトリ名がなければ詳細の欄を省く。保存日時は一覧と同じ `toLocaleString()` で表示し、回答コードは保存されているときだけ `<pre><code>` で表示する。
- 詳細APIの `review` で、期限前や完了の記録を含む1件の状態が分かる。端末のローカルタイムは期限の日付表示に使う。
  期限到来の欄だけオレンジ（`#FFE2B8` / `#C46A00`）にし、期限前と完了は予定や結果の確認だと分かるようにする。

## 未決

一覧から実際に保存した記録を見返せることは、ユーザーによる実サーバーでの確認が残る。
