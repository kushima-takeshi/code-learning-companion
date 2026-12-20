# CIは変更に関係するジョブだけ中身を実行する

日付: 2026-12-10。[PR #105](https://github.com/kushima-takeshi/code-learning-companion/pull/105) で `.github/workflows/ci.yml` に入った。その後、このファイルは変わっていない。

## 背景

PR #105 の前は、`pull_request` でも `main` への push でも、`backend`・`frontend`・`mcp` が毎回検査本体まで実行していた。文書だけの変更でも、関係ない検査が走っていた。

## 決めたこと

- `pull_request` でも `main` への push でも、同じ判定にする。`main` だから毎回3ジョブとも検査本体を実行する、にはしない。
- 先に `changes` が変更ファイルを見て、結果が変わり得るジョブだけ検査本体を実行する。
- 関係ないジョブもジョブ自体は起動する。中身のステップだけを省き、成功で終える。
- ワークフローの起動条件に `paths` は付けない。
- 比較先が取れないとき、分類できないファイルがあるとき、`changes` が失敗したときは、省かずに検査を実行する。

パスの細かい決め方は、`.github/workflows/ci.yml` の先頭コメントを正本にする。

## 理由

関係ない検査を省き、待ち時間を短くするため。PR #105 の本文と、`ci.yml` の先頭コメントに同じ方針が書いてある。

文書だけの確認用ドラフト [PR #106](https://github.com/kushima-takeshi/code-learning-companion/pull/106) では、`docs/` の Markdown だけを変え、3ジョブとも起動して検査本体を省き、成功で終わった。PR #106 はマージしていない。

## 却下した案

- `main` への push 時は毎回全ジョブの検査本体を実行する案。`pull_request` と同じ判定にするため採らなかった。`ci.yml` は「main への push だからといって、3つとも実行はしない」と書いている。
- ワークフローの起動そのものを `paths` で省く案。起動を省くと、必須チェックが pending のまま残り、マージできなくなる、と `ci.yml` に書いてある。
- ジョブ自体を `if` で省く案。画面上は skipped になる。`changes` が失敗したときに下のジョブまで省かれると、検査しないまま通過し得る。そのためジョブは起動し、`changes` が失敗したときは検査を実行する。

## 影響範囲

- `.github/workflows/ci.yml` の `changes` と、`backend`・`frontend`・`mcp`。
- PR と `main` への push の両方。
- 文書だけの変更では、3ジョブは起動するが検査本体は省く。`.github/workflows/` や `docker-compose.yml` を変えたときは、3つとも検査する。
- `backend` は、検査本体を省くときも PostgreSQL の起動だけは行われる。`services` はステップの条件では止められない、と PR #105 の本文にある。
