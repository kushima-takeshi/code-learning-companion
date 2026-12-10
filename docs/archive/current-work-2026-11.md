# 現在の作業の記録（2026-11）

2026-11-04の整理で [現在の作業](../current-work.md) から移した、2026-11の完了した日付付き記録。履歴であり、現在地・未決の正本ではない。
本文は移動時のままのため、文中の相対リンクは元の `docs/current-work.md` の配置を前提としている。

## 前回PR #26の確認結果（2026-11-01）

- `Service.List(ctx, userID, limit, offset)`、`RecordSummary`、`ListPage`を追加。本人限定・保存日時とIDの降順・空一覧・上限と末尾・DB障害を実DBで確認した。
- `connectiontoken.Service.RequireToken`と専用コンテキストを追加。`GET /learning-records`へ接続し、Webの本人認証とは分離した。初期20件・最大100件、開始位置`offset`、応答の`has_more`で続きの有無を示す。カーソル方式や特定のAIツールに固定しない。
- 実DBのHTTPテストで、本人分離、0件、20/100件、ページ末尾、他人のCookieを同時送信した場合、原本・本文・所有者情報の非公開、不正クエリ、無効・期限切れ・失効済み、認証を先に行うこと、照合／一覧DB障害、管理APIの拒否を確認した。読むだけで期限を延長しない。
- Docker内で`LEARNINGRECORD_TEST_DATABASE_URL`と`CONNECTIONTOKEN_TEST_DATABASE_URL`を指定し、`go test ./... -count=1`が成功。`go vet ./...`・gofmt・`git diff --check`・更新文書のローカルリンク確認も成功。他パッケージの外部DB・MinIOを使うオプトイン統合テストは未設定・未実行。
- 通常開発DBはversion=4、dirty=falseのまま。テスト用スキーマ残存0。マイグレーション追加・通常DBへの5適用・実行中APIの再起動・ブラウザ／MCP操作は行っていない。
- 実装コミットは`b1cf503`（内部一覧取得）、`249e4c5`（Bearer認証とHTTP入口）。仕様・検証記録は`76b1413`として分離した。3コミットをプッシュしてPR #26を作成済み。PR作成記録はさらに別の文書コミットにする。ロードマップ・処理フロー・クラス図を現在のコードと照合し、画像として作成済み。ローカル説明画像の`output/`はコミット対象外。

## レビュー中の修正：offsetの32ビット制約を撤回（2026-11-01）

- ユーザーの指摘を受け、業務上の根拠がなかった`MaxListOffset`を削除した。内部の一覧取得は`offset >= 0`を検証し、HTTP入力は`strconv.Atoi`でGoの`int`へ変換する。1〜100件の`limit`、負数・不正形式・重複・未知項目の拒否は維持する。
- 32ビットを超える開始位置と実行環境の`int`最大値を受け付ける回帰テストを先に追加し、旧実装でFAILすることを確認した。修正後、64ビット環境で`offset=2147483648`と`int`最大値のHTTP取得が200の空一覧になること、`int`を超える値は400になることを実DBで確認した。
- 学習記録パッケージ、および学習記録・連携トークンの実DB接続先を指定した`go test ./... -count=1`が成功。`go vet ./...`も成功。巨大な開始位置の負荷対策・保存件数の制限とは別の変更であり、これらの性能保証や業務上限を追加したものではない。
- 元のコミットの解説中に見つかった修正として、履歴を書き換えず追加コミットでPR #26へ反映する。

## 保存・詳細取得APIの確認結果（2026-11-01）

- 保存は`POST /learning-records`。既存の`SaveInput`・`DecodeSaveInput`・`Save()`へ接続し、読み込み段階で1 MiBに制限した。1〜10問を受け付け、未知項目・不正JSON・検証失敗では保存しない。
- 保存成功と同じ内容の再送は200で、所有者IDを除いた`id`・`request_id`・`theme`・`questions`・`created_at`を返す。同じ要求IDで異なる内容は409。順次再送・6件の同時再送で重複せず、競合で元記録が変わらないことを実DBで確認した。
- 詳細取得は`GET /learning-records/{id}`。保存応答と同じ形式の本文を返す。他人と存在しないIDは同じ404、不正UUIDは400、認証とDB障害は401と500に分ける。
- 両入口は既存の連携トークン認証で保護。認証を本文読み込み・ID検証より先に行い、Web Cookieだけでは拒否する。異なる所有者のCookieを同時送信してもBearerの本人で保存・取得する。所有者情報を応答せず、有効期限は延長しない。
- TDDで、保存テストは未実装時の405、詳細テストは未実装時の404でFAILし、各実装後にPASSした。1/10問、0/11問拒否、本文容量、未知項目、エラー項目位置、順次・同時再送、競合、本人分離、認証拒否、照合・保存・取得DB障害を実DBで検証した。
- Docker内で学習記録と連携トークンの実DB接続先を指定した`go test ./... -count=1`、`go vet ./...`が成功。他パッケージの外部DB・MinIOを使うオプトイン統合テストは未設定・未実行。
- 今回の保存・詳細HTTPテストを対象に`go test -race ./internal/learningrecord -run 'TestLearning(Save|Get)' -count=1`が実DBで成功。gofmtの差分なし、`git diff --check`、更新文書のローカルリンク確認も成功。通常開発DBはversion=4・dirty=false、race検査後もテスト用スキーマ残存0。
- 実装コミットは`0082f1f`（保存API）、`0b4831e`（詳細取得API）。仕様・検証記録は`fcca33e`に分けた。通常開発DBへのマイグレーション適用、実行中APIの再起動、ブラウザ・MCPでの操作は行っていない。

前PRから引き継いだレビュー状況（当時のメモを保全。マージ済みという事実とは区別する）:

[PR #26](https://github.com/kushima-takeshi/code-learning-companion/pull/26)のレビューは、内部一覧取得と認証・HTTPハンドラまでユーザー確認済み。`rows.Scan`の書き込み、`limit+1`での続きの判定、クエリ解析・重複／空値の拒否・`Atoi`による整数変換を説明し、ユーザーからハンドラ確認OKの返答を得た。次は`76b1413`の仕様・検証記録を確認する。文書の説明を提示しただけでレビュー完了とは扱わない。

## 2026-11-01: GitHub ActionsのCI

- ユーザー依頼により、PRとmainへのpushで動く最小のCIを`.github/workflows/ci.yml`に追加した。機能開発の現在地（接続UXの後続）は変えていない。アプリのコードは変更していない。
- バックエンドはGo 1.26.10で`go vet ./...`、`gofmt -l`の差分検査、`go test ./... -count=1`を実行する。Postgres 16をサービスコンテナで起動し、`LEARNINGRECORD_TEST_DATABASE_URL`と`CONNECTIONTOKEN_TEST_DATABASE_URL`をdocker-composeと同じ`clc`ユーザー・`clc`データベースへ向ける。学習記録と連携トークンのテストは、専用スキーマを作り`migrations`のSQLを自分で適用する。
- ローカルのPostgreSQL 16で同じ環境変数を指定し、`go test ./... -count=1`、`go vet ./...`、gofmt差分なしを確認した。スキップは既存条件どおり`TestImportIntegration`（`PRIMPORT_INTEGRATION_TEST=1`とMinIO）と`TestMinIOPutDelete`（`MINIO_INTEGRATION_TEST=1`）のみ。
- フロントエンドはNode 22で`npm ci`、`npm run lint`、`npm run build`が成功した。テストスクリプトはpackage.jsonにない。lintは`src/App.tsx`の警告1件で終了コード0。
- ブランチ保護でCI成功を必須にする設定は、リポジトリ設定であり、この作業では変更していない。
- GitHub Actionsの[実行 41298028013](https://github.com/kushima-takeshi/code-learning-companion/actions/runs/41298028013)で、ジョブ`backend`と`frontend`が成功した。`go test`はconnectiontoken、learningrecord、github、primport、storageがok。PR取り込みとMinIOの統合テストはオプトイン変数を付けていないので、既存のSkipに従う。フロントエンドはlintとbuildが成功し、ビルドは92msで完了した。PRは[#27](https://github.com/kushima-takeshi/code-learning-companion/pull/27)。


## PR #28作成記録（2026-11-01）

- 保存・詳細取得APIの3コミットをプッシュし、[PR #28](https://github.com/kushima-takeshi/code-learning-companion/pull/28)をmain向けに作成した。open・未マージ、意図した13ファイル、プッシュ済みheadを確認。GitHub連携ツールは作成権限不足のため、既存のGitHub CLI認証で作成し、このチャットへ添付した。
- 全体ロードマップ、処理フロー、関連型のクラス図を`output/save-detail-*.png`に作成して表示とコードを照合した。クラス図ではHandlerのSave/Get、既存Service・DB、入力・内部Record・公開応答・問題と回答・フィードバック・検証エラーの関係、通常関数とメソッドの区別を確認した。画像はローカル説明用でPRに含めない。
- 実装・仕様コミット`fcca33e`をheadとするCIの[実行 41316595567](https://github.com/kushima-takeshi/code-learning-companion/actions/runs/41316595567)でbackend・frontendとも成功。PR作成記録の文書コミット`714e447`反映後も、[実行 41316699066](https://github.com/kushima-takeshi/code-learning-companion/actions/runs/41316699066)でbackend・frontend両方の成功を確認済み。
- PR作成記録を別の文書コミットにし、マージは行わない。未コミットだった前PRのレビュー引き継ぎ内容を今回の進捗文書に保全済みで、作業前のstashも保持している。


## PR #28の確認と引き継ぎ（2026-11-02）

- 保存APIの`0082f1f`は、保存ルート・Handler.Save・公開応答・テストを解説し、ユーザーから「OK、次」の返答を得た。
- 詳細取得APIの`0b4831e`は、ルート・UUID検証・本人限定取得・404と500の区別・テストを解説し、ユーザーから「これもOK、次」の返答を得た。コード2コミットの解説・ユーザー確認は完了。
- ユーザーから「文章の解説はしなくていい」と指示があったため、文書コミット`fcca33e`とPR作成記録`714e447`の追加解説は不要。文書の個別レビュー完了とは区別する。
- 次回も参照できるよう、この文書の現在地・次の一手・確認状況を整理するよう依頼された。今回変更したのはこの文書のみで、アプリのコード変更・テスト再実行・コミット・プッシュ・マージは行っていない。
- 続いてユーザーから、この文書の更新をコミット・プッシュしてPR #28へ含める依頼を受けた。PRがopen・未マージで、作業ブランチがPRのheadと一致することを確認し、この文書だけを反映対象とする。`output/`の説明画像・生成スクリプト等は従来どおりローカル説明用でコミット対象外。次回は`git status`とPR #28の最新状態を確認して作業を始める。

## PR説明の型（2026-11-02）

- 作業開始時の origin/main は、PR #28 のマージコミット `f51f8b0`。機能の現在地は変えていない。再接続・画面・MCPは未実装のまま。
- `.github/pull_request_template.md` を追加した。PR説明は、何を変えたか、なぜ変えたか、追加・変更したテストケースの一覧、どう確認したか、レビューで特に見てほしい点、変更規模の順で短く書く。
- テストケースは名前と、そのケースが確認する内容を1行で書く。期待値を変えたときはその点も書く。対応する `docs/specs/` の条件があれば同じ行に示す。人がテストコードを読まなくても、足りないケースに気づけるようにする。
- `AGENTS.md` に、PRを作るときはこの型で説明を書く旨を1項目追加した。
- アプリの Go / React コードは変更していない。手元の `go test` と frontend の lint / build は再実行していない。確認は PR の CI `backend` と `frontend` で行う。
- [PR #30](https://github.com/kushima-takeshi/code-learning-companion/pull/30) を main 向けに作成した。head `3fbbaa7` の CI [実行 41423741906](https://github.com/kushima-takeshi/code-learning-companion/actions/runs/41423741906) で `backend` と `frontend` が成功した。
- 「レビューで特に見てほしい点」の案内を更新した。仕様に明示がない判断を最優先にし、認証・トークン、削除・上書き、DBトランザクション、同時実行・再送、呼び出し側への影響、他のやり方があり得た設計を、ファイルと関数つきで書く。該当がなければ「なし」。「何を変えたか」「なぜ変えたか」の繰り返しは書かず、人の判断が必要な箇所だけを書く。head `fadfa4b` の CI [実行 41427566982](https://github.com/kushima-takeshi/code-learning-companion/actions/runs/41427566982) で `backend` と `frontend` が成功した。
- 本体コードがないPRでは、ルール・設定・テンプレート・文書で人の判断が必要な箇所をファイルと節で書く。「なし」は、それらも無いときだけ書く。head `2312220` の CI [実行 41428403864](https://github.com/kushima-takeshi/code-learning-companion/actions/runs/41428403864) で `backend` と `frontend` が成功した。

## 取り込み前のPR範囲と次の一手（2026-11-05に現在の作業から移した原文）

2026-11-05に origin/main を取り込み、[PR #28](https://github.com/kushima-takeshi/code-learning-companion/pull/28)、[PR #29](https://github.com/kushima-takeshi/code-learning-companion/pull/29)、[PR #30](https://github.com/kushima-takeshi/code-learning-companion/pull/30) がマージ済みであることを [現在の作業](../current-work.md) に書いた。そのとき現在の作業に残っていた、進行中のPRとして書いてあった文をここに移した。履歴であり、現在地の正本ではない。

整理前の更新日と、再接続を未実装としていた現在地:

更新日: 2026-11-02

現在地: 保存入力の検証・JSON読み込みに加え、GoからのDB保存・本人の記録取得・要求ID検索を実装し、実DBテストで確認済み。保存の入口`Save()`と順次再送・同時送信の分岐も実装・実DB検証済み。保存入力の1〜10問・最大1 MiB・未知項目拒否も実装・検証済み。連携トークンの内部発行・一覧・照合・失効も実装・実DB検証済み。Web認証で保護したトークン管理API（発行・一覧・失効）とサーバーへの接続も実装・実DB検証済み。新規トークンの90日期限もTDDで実装・実DB検証済み。学習記録の一覧・保存・詳細取得APIと連携トークン認証のHTTP入口を実装・実DB検証済み。再接続・画面・MCPは未実装。

| 2. AIツールとアプリの接続 | 進行中。連携トークンの内部処理をPR #23で実装／実DB検証済み。管理APIは実装／実DB検証済み。学習記録の一覧・保存・詳細API・Bearer認証を実装／実DB検証済み。再接続・画面・MCPは未実装 | 主に順序2 |

整理前の現在の作業にあったPR範囲:

今回のPR範囲は、ブロック2の連携トークン認証付き学習記録保存・詳細取得API。[PR #28](https://github.com/kushima-takeshi/code-learning-companion/pull/28)をmain向けに作成済み。2026-11-02の確認時点でopen・未マージ。次の作業開始時にも最新状態を確認する。前回の[PR #26](https://github.com/kushima-takeshi/code-learning-companion/pull/26)はGitHubでマージ済みを確認し、最新origin/main（`32eba97`）から`codex/learning-record-save-detail-api`を作成した。既存の未コミットのレビュー引き継ぎメモは保全して引き継いだ。ユーザーは保存・詳細取得APIの契約に合意し、今回のPR単位で直接実装・検証・コミット・プッシュ・PR作成まで進め、途中の実装や確認をユーザーへ振らないよう依頼した。この許可は今回のPRの範囲に限る。HTTP経由の固定データの保存・再取得までを検証し、接続画面・再接続・MCP・定期整理とブロック2全体の完了は後続とする。

main側で置き換わっていたPR範囲:

今回のPR範囲は、ブロック2の再接続のサーバー処理（保存先・開始／状態取得／完了／やり直しAPI・一覧成功との連携・排他制御・未完了24時間の拒否）。ユーザーはこのPR単位で設計・直接実装・実DB検証・小さなコミット・プッシュ・PR作成まで任せ、途中の実装や確認をユーザーへ振らず進めるよう依頼した。この許可は今回の範囲に限る。前回の[PR #28](https://github.com/kushima-takeshi/code-learning-companion/pull/28)は2026-11-02にGitHubでマージ済みを確認し、最新origin/main（`f51f8b0`）から`codex/connection-reconnect-api`を作成した。未追跡の説明画像`output/`は保全し、コミット対象に含めない。[PR #29](https://github.com/kushima-takeshi/code-learning-companion/pull/29)をmain向けに作成済み。接続画面・MCP・定期整理・ブロック2全体の完了は後続とする。

整理前の次の一手:

PR #28 は origin/main の `f51f8b0` でマージ済み。いまのPRは説明の型の追加（[PR #30](https://github.com/kushima-takeshi/code-learning-companion/pull/30)）で、機能の現在地は変えない。このPRのマージ後、機能作業は項目2の再接続から続ける。

1. [PR #28](https://github.com/kushima-takeshi/code-learning-companion/pull/28)の保存API（`0082f1f`）と詳細取得API（`0b4831e`）は、1コミットずつ解説し、ユーザーから両方ともOKを得た。実装・実DB検証・コミット・プッシュ・PR作成とPR作成記録のhead（`714e447`）のCI成功まで確認済み。ユーザーは文書の解説は不要と指示しており、`fcca33e`・`714e447`の説明待ちにはしない。文書を個別レビュー済みと扱うものではない。次の作業開始時はPRのマージ状態と作業ツリーを確認し、次のPR範囲を決める。マージ・新規実装は今回の引き継ぎ更新では行わない。
2. 後続は再接続の保存先・API・排他制御、接続画面・MCP、定期整理を分けて設計・実装する。接続名の初期値「AIエージェント」・任意編集、既存接続を維持する追加、確認後の置き換え、状態からの再開、重複制御、未完了24時間、使用不能後30日保持、1日1回整理は合意済みだが未実装。一覧成功から再接続確認状態への記録も未実装。
3. 1つのAIツールから本人認証し、確認した固定データを保存・再取得する最小試作を通す。HTTPテスト成功だけでMCP・スキルの接続試作を完了扱いしない。
4. 保存・一覧・詳細APIの契約は仕様03、認証契約は仕様07へ記録済み。MCPツール名など後続契約は未確定で、旧草案の値をそのまま採用しない。

main側で先に足されていた次の一手:

1. [PR #29](https://github.com/kushima-takeshi/code-learning-companion/pull/29)の`7c0d642`（保存先・内部処理）と`47ab00c`（HTTP連携）を順に確認する。実装・実DB検証・コミット・プッシュ・PR作成済み。CIの結果とマージ状態は次の作業開始時にも確認する。マージは依頼に含めず実行しない。PR #28の保存／詳細APIはユーザー確認済み・マージ済み。前PRの文書解説待ちにはしない。
2. 後続は接続画面（初期名「AIエージェント」・追加／再接続・原本一度だけ表示・状態からの再開）とローカルMCPを分けて進める。MCPツール名など後続契約は未確定で、旧草案をそのまま採用しない。
3. 1つのAIツールから本人認証し、確認した固定データを保存・再取得する最小試作を通す。HTTPテスト成功だけで接続試作や全体ブロック2を完了扱いしない。
4. 使用不能後30日保持・1日1回整理は合意済みだが未実装。実行基盤・再試行・再接続管理情報の保持範囲と、外部キーを解消する削除順序を整理機能の実装前に設計する。

未決表の決める段階も、再接続の実装前という文言だった。項目自体は未決のまま、現在の作業では決める段階だけを書き換えた。

| 期限切れ・失効済みトークンでの再接続開始 | 未決。PR #29のレビュー指摘。期限切れ・失効済みのトークンで再接続を始められること。仕様07に明示がない | 再接続の実装前 |
| 使えない新しいトークンの一覧表示 | 未決。PR #29のレビュー指摘。使えない新しいトークンを一覧で有効と出すこと。仕様07に明示がない | 一覧・再接続の実装前 |

## 学習履歴の一覧画面（2026-11-19）

[PR #79](https://github.com/kushima-takeshi/code-learning-companion/pull/79) の時点では、詳細画面と遷移は後続のPR5で扱い、画面のパスを `/learning-records/{id}` とする予定だった。

## 復習の通知ログ（PR #94）

JSTの日付と08:00の境界、同日の再起動・並行実行、期限到来件数を PostgreSQL で確認した。定期処理の起動直後・失敗後の次回実行・停止もテストで確認した。`go vet ./...` と `go test ./... -count=1` は成功。

ログ版は当日行を `ON CONFLICT DO NOTHING RETURNING` で先に挿入し、コミット後に新規行の分だけ出力した。ログ前にプロセスが止まると記録だけが残った。リンクは `CORS_ORIGIN` から渡し、実送信時に専用設定を分けるか再検討するとしていた。[ログ版の学習ノート全文](https://github.com/kushima-takeshi/code-learning-companion/blob/9285a7e/docs/learning/review-notification-log.md)。

機能PRの前に合意した4行

- 決めたこと: 1日1回、08:00 JST以降に期限到来の復習があるユーザーごとに、件数とアプリへのリンクをログに出す。実メールは送らない。
- 理由: 学習内容をメールに載せず、ユーザーごとに日本時間の通知日を記録して同日の二重通知を防ぐ。
- 触る場所: Goサーバーの定期処理、通知記録テーブル、そのテスト。
- 危ない点: 再起動時の二重通知、日本時間の日付の境目。

## Issue #88 より前の復習欄

詳細画面の `loadRecord` と `loadDueReview` は並行に実行した。後者が `GET /web/reviews/due` の行とデコードしたパスのIDを照合し、一致した記録だけに段階・期限、結果ボタン、コピーボタンを出した。期限一覧の401以外の失敗は記録本文を残して取得エラーを表示した。コピーボタンの表示はこの絞り込みに依存し、完了表示と期限前の先行保存導線は後続の検討としていた。

## 詳細の復習状態（PR #95、Issue #88）

詳細APIは期限直前・ちょうど・到来後・全段階完了、期限一覧との一致、Bearer詳細と保存応答の互換性を実DBで確認した。画面は予定・完了の表示、期限到来時の保存・コピー、詳細から期限一覧APIを呼ばないことをVitestで確認した。

## 2026-12-10に現在の作業から移した節

2026-12-10に [現在の作業](../current-work.md) から移した、2026-11の日付付き節と、完了した次の一手の1〜4。履歴であり、現在地・未決の正本ではない。
本文は移動時のままのため、文中の相対リンクは元の `docs/current-work.md` の配置を前提としている。
次の一手の1〜4には、元のファイルで見出しが無かったので、移動先で見出しを1つ足した。本文は変えていない。

## PRレビュー・コード解説の進め方（2026-11-18）

- [伴走ルール](../AGENTS.md)に、対象PRの差分全体をAIが確認したうえで、ユーザーへは現在地・変更範囲・確認の終点を示し、実コード・呼び元・テストを必要な深さで説明する手順を記録した。コミット途中の挙動とPRの最終状態、コード読解と実行検証を区別する。
- PR #65の解説には25分を3セット使った。今後は1本25分程度を目安に、確認問題と理解済みの説明の繰り返しを減らす。図の切り替えは理解に役立ったため、枚数に一律の上限を設けず、現在地や疑問に応じて使う。短縮後に25分で進められるかは次のレビューで確認する。
- ユーザーの指示により、レビューの指摘・確認事項がまとまったら投稿前の確認を挟まず、対象PRに通常のコメントとして直接投稿する。PR #65には[レビューコメント](https://github.com/kushima-takeshi/code-learning-companion/pull/65#pullrequestreview-5951514416)を投稿した。タイトル修正、起動・停止の動作確認、終了完了を待たない設計への見解が返り、追加の修正依頼は不要と判断した。PR #65は取り込み済み。
- この文書更新はレビュー手順の記録であり、アプリの実装・検証結果を追加するものではない。次の実装範囲は全体ブロック3を参照する。

## 再接続サーバー処理の確認結果（2026-11-02 昼）

- マイグレーション6に再接続操作を保存する。旧新トークンの所有者一致を複合外部キー、同じ旧トークンの進行中／完了済み1件を部分一意制約で保証する。原本はハッシュだけを保存し、原本を発行成功応答以外で返さない。
- 旧トークン行を先にロックし、開始・確認・完了・やり直しを直列化する。6件の同時開始で新規発行1件、6件の同時完了で同じ完了日時、完了とやり直しの競合で片方だけ成功することを実DB確認した。未完了の新トークンを再接続対象にする連鎖は409で拒否する。
- `POST /connection-tokens/{id}/reconnections`、`GET /connection-reconnections/{id}`、`POST /connection-reconnections/{id}/complete`・`restart`を既存Web認証・CSRF保護へ接続。本人分離、Bearerだけの拒否、パス検証、本文／クエリの拒否、4 KiB上限、no-store、原本の非再表示を実DB検証した。API契約は[仕様07](specs/07-agent-connection.md)に記録。
- 新トークンの`GET /learning-records`成功を確認状態へ記録し、0件も成功とする。HEAD・不正クエリ・旧／別トークン・保存／詳細取得・DB障害では確認しない。確認状態だけでは旧トークンを失効しない。
- Webの完了要求で旧トークンの失効と完了状態を原子的に保存する。やり直しは未完了の新トークンの失効・退役・新規発行を原子的に行う。DBの更新／発行失敗を注入し、旧状態・旧トークン・前の新トークンを保つロールバックを確認した。古い操作からの完了／やり直しは409で拒否する。
- 未完了24時間ちょうどから、新トークンを認証時に拒否する。期限直前／ちょうど、確認後でも未完了の期限切れ、HTTPの保存・一覧・詳細の401、旧トークンの維持、完了後の90日期限の維持を確認した。定期整理に依存しない。
- TDDで内部処理の未実装コンパイル失敗、HTTP入口未登録の404、一覧成功の確認連携未実装によるpending／200の失敗を確認後、それぞれ実装してPASSした。
- Docker内で両パッケージの実DB接続先を指定した`go test ./... -count=1`と`go vet ./...`が成功。追加の完了ロールバック／同時完了も含め、`go test -race ./internal/connectiontoken ./internal/learningrecord -count=1`が実DBで成功。他パッケージの外部DB・MinIOを使うオプトイン統合テストは未設定・未実行。
- 専用スキーマのup/down/upとアカウント削除CASCADEを確認。downによる未完了新トークンの復活も防ぐ。通常開発DBはversion=4・dirty=false、テストスキーマ残存0。通常DBへの5／6適用・実行中APIの再起動・ブラウザ／MCP操作は行っていない。
- 実装コミットは`7c0d642`（保存先・内部処理・期限判定）と`47ab00c`（Web API・一覧成功との連携・追加回帰テスト）。文書と検証記録は`a0dba80`へ分離し、3コミットをプッシュして[PR #29](https://github.com/kushima-takeshi/code-learning-companion/pull/29)を作成した。PR作成記録は追加の文書コミットとする。GitHub連携ツールの作成操作は権限不足403だったため、GitHub CLIで作成し、このチャットへ添付済み。ロードマップ・処理フロー・クラス図は実装と照合して画像を作成した。

## 接続一覧から未完了の置き換え先を外す（2026-11-06）

- `GET /connection-tokens` と `Service.List` は、`connection_reconnections.state` が `completed` でない `new_token_id` を返さない。`pending`・`confirmed`・`superseded`・`expired` と、24時間を過ぎても状態が `pending` または `confirmed` のままの置き換え先を含む。完了した新しいトークンは残し、使えるかは `expires_at` と `revoked_at`。旧トークンは途中でも残す。
- 認証の拒否、失効、再接続の開始・確認・完了・やり直しは変えていない。期限内の未完了の置き換え先は、一覧に出なくても学習記録APIでは今までどおり使える。
- 失敗するサービス統合テストと HTTP 一覧テストを先に確認し、その後に `List` の SQL で外した。`CONNECTIONTOKEN_TEST_DATABASE_URL` と `LEARNINGRECORD_TEST_DATABASE_URL` を指定した `go test ./... -count=1` と `go vet ./...` が成功。PR取り込みと MinIO のオプトイン統合テストは未設定・未実行。画面・ブラウザ・MCPは未確認。全体ブロック2の完了とは扱わない。
- 仕様は [仕様07](specs/07-agent-connection.md)。説明は [接続一覧](learning/token-list.md)。ブランチは `cursor/hide-incomplete-reconnect-tokens-36d5`。[PR #37](https://github.com/kushima-takeshi/code-learning-companion/pull/37)。

## 完了した次の一手1〜4（2026-12-10に現在の作業から移した原文）

取り込み前のPR範囲と、当時の次の一手の原文は [2026-11の記録](archive/current-work-2026-11.md) に残した。下の1〜4は完了した記録で、いまの実装対象ではない。

1. 接続画面のうち、追加・一覧・原本の一度表示・名前変更・失効・使えない行の「作り直す」に加え、再接続の欄（開始・手動の状態確認・完了・やり直し）も入った。未完了の置き換え先は接続一覧に出さない。409 `token_unavailable` のときは追加欄へ同じ名前を入れて案内し、追加するまで発行しない。ローカルMCPは [Issue #44](https://github.com/kushima-takeshi/code-learning-companion/issues/44)。目的: 薄いローカルアダプターから連携トークンで学習記録APIを呼ぶ。契約案は [仕様08](specs/08-local-mcp.md)。一覧・保存・詳細取得の3つ。名前は `list_learning_records`、`save_learning_record`、`get_learning_record` で確定。旧草案は採用しない。stdioで3ツールを実装した。一覧は任意の `limit` と `offset` を、指定時だけクエリで送る。保存の `validation_failed` は `details` の `path`、`code`、`allowed_values` を返す。2026-11-16に、Cursorのstdioで一覧（引数なし、limit 1・offset 0）、保存（成功と type=multiple_choice の400 validation_failed）、詳細取得を確認した。Issue #44 と全体ブロック2は完了。次はブロック3。説明は [一覧](learning/mcp-list.md)、[保存](learning/mcp-save.md)、[詳細](learning/mcp-get.md)。説明は [接続画面](learning/connection-screen.md)、[再接続の画面](learning/reconnect-screen.md)、[接続一覧](learning/token-list.md)。全体ブロック2は完了。次はブロック3。
2. 1つのAIツールからの最小試作は [Issue #45](https://github.com/kushima-takeshi/code-learning-companion/issues/45)。2026-11-16にCursorのstdioで本人の保存・再取得を確認し、2026-11-17に別ユーザーの記録は `404 record_not_found` で、一覧にも出ないことを確認した。Issue #45は2026-11-17に完了として閉じた。この確認はCursorで行った。最初のAIツールはCursorで決めた。全体ブロック2は完了。次はブロック3。
3. 使用不能トークンの定期整理は [Issue #46](https://github.com/kushima-takeshi/code-learning-companion/issues/46)。目的: 使用不能後30日保持し、1日1回整理する。削除は `CleanupUnusableTokens` で実装し、実DBで確認した。起動直後に1回実行し、その後は24時間ごと。失敗はログのみで、即時再試行しない。#46 と全体ブロック2は完了。次はブロック3。説明は [定期整理の削除](learning/token-cleanup.md)。
4. 保存・一覧・詳細APIの契約は仕様03、再接続を含む認証契約と接続画面は仕様07へ記録済み。

## 接続画面（2026-11-06）

ログイン後の単一ページで、取り込み履歴の下に「AIツールの接続」を置いた。別ルートは無い。追加は既存の発行API、名前変更は `POST /connection-tokens/{id}/rename`、失効は既存の失効API。原本は発行成功の直後だけ文字列と「コピーする」で出し、一覧には出さない。使える行は「名前を変える」と「失効」、使えない行は「作り直す」。作り直すは追加欄へ同じ名前を入れるだけで、発行しない。使える行の「再接続」は次の節。説明は [学習ノート](learning/connection-screen.md)。

確認: 名前変更の内部処理は `Rename` が無くコンパイルに失敗し、HTTPはルート未登録の404で失敗することを確認してから実装した。`CONNECTIONTOKEN_TEST_DATABASE_URL` と `LEARNINGRECORD_TEST_DATABASE_URL` を PostgreSQL 16.15 の `clc` へ向け、`go test ./... -count=1` と `go vet ./...` が成功。Goは1.26.0。テスト用スキーマの残存は0。画面は Vitest 22件が成功。ブラウザではモックAPIに対して、追加・原本表示・コピー・名前変更・失効・作り直す・再追加・ログアウトを操作した。実Goサーバーをブラウザから叩く確認は、起動にMinIOとGitHub OAuthが要るため未実施。PR取り込みとMinIOのオプトイン統合テストは未設定・未実行。Docker内では実行していない。main の一覧除外と合流したあと、同じ実DBで `go test ./... -count=1` と `go vet ./...`、Vitest 22件が再び成功した。実Goサーバーとのブラウザ結合は、この合流後も未実施。2026-11-07に、ユーザーが PR #39 の接続画面を手元の実サーバーで手動確認した。再接続の操作はこの確認に含まれない。

## 使えない旧トークンからの再接続開始（2026-11-06）

期限ちょうど以降、または失効済みの旧トークンに対して新しい再接続を始める要求を、`Service.StartReconnect` が `ErrTokenUnavailable` で拒否する。HTTPは409 `token_unavailable`。新しいトークンも再接続の行も作らない。時刻は `s.now`。進行中（再接続の24時間以内）と完了済みが既にある開始再送は同じ操作を返す。24時間を過ぎた未完了で旧トークンも使えないときは、退役せず拒否する。この重なりは仕様07に明示がない。一覧の「作り直す」は接続画面で実装した。再接続開始の409からは、追加欄へ同じ名前を入れて案内する。追加するまで発行しない。説明は [再接続の開始](learning/reconnect-start.md)、[再接続の画面](learning/reconnect-screen.md)、[接続画面](learning/connection-screen.md)。

確認: バックエンドで `CONNECTIONTOKEN_TEST_DATABASE_URL` と `LEARNINGRECORD_TEST_DATABASE_URL` を PostgreSQL 16 の `clc` データベースへ向け、`go test ./... -count=1` と `go vet ./...` が成功。Goは1.26.10。テスト用スキーマの残存は0。追加前に、拒否を期待するテストが開始成功（HTTPは201）で失敗することを確認した。Docker内では実行していない。PR取り込みとMinIOのオプトイン統合テストは未設定・未実行。この時点ではブラウザ・MCP・接続画面は未検証。接続画面の確認は上の節。

## 再接続の読み方（2026-11-06）

実装の説明は [学習ノートの一覧](learning/README.md) を先に読む。説明は当たる節へ織り込み、末尾へ足さない。2026-11-06に、1本だったノートを機能ごとに分けた。使えない旧トークンからの新規開始は [再接続の開始](learning/reconnect-start.md)、未完了の置き換え先を一覧から外す説明は [接続一覧](learning/token-list.md)。分けた前の本文は [分割前のノート](archive/learning-reconnect-before-split-2026-11-06.md)。

## 再接続の画面（2026-11-07）

使える行の「再接続」で、その行の下に欄を開く。別ページにもダイアログにもしない。「状態を確認する」を押したときだけ `GET /connection-reconnections/{id}` を呼ぶ。`confirmed` のときだけ「置き換えを完了する」を出す。一定間隔の再取得も、確認できた瞬間の自動完了もしない。原本は開始とやり直しの応答だけ、React の state に置く。`pending`、`confirmed`、`completed` 以外では出さない。localStorage と sessionStorage には書かない。「やり直す」は確認してから未完了の新しいトークンを失効して発行し直す。`expired` はやり直しAPIを呼ばず、開始APIで改めて始める。`superseded` は開始の再送で今の操作を開く。409 `token_unavailable` は追加欄へ同じ名前を入れ、追加するまで発行しない。設定文の雛形とMCPの手順は出さない。バックエンドの再接続APIは変えていない。説明は [再接続の画面](learning/reconnect-screen.md)。

確認: フロントエンドで `npm test` が40件成功、`npm run lint` と `npm run build` が成功。lint の既存警告は `App.tsx` の effect 内 setState で、この変更では触っていない。ブラウザでは、モックAPIに対して、使えない開始の案内、行内の開始、原本の一度表示、確認前は完了ボタンが無いこと、もう一度確認して `confirmed` になってから完了すること、完了後の一覧の更新を操作した。2026-11-10に、開始から完了まで実Goサーバーで確認済み。やり直しは2026-11-12に実Goサーバーで確認済み。使えない行の409は2026-11-12に実Goサーバーで確認済み。再接続の24時間経過は2026-11-17に実サーバーで確認済み。旧トークンは一覧に使え、再開で旧操作は expired、新しい操作は pending。期限切れ操作の新トークンは2026-11-18に実サーバーで401、completeは409 `reconnection_conflict`。DBで `created_at` を25時間前、`expires_at` を1時間前へずらした。`state` は `pending` のまま。旧トークンの一覧は200。詳細は次の節。Goのテストはこの変更では回していない。サーバーの挙動は変えていない。PR取り込みとMinIOのオプトイン統合テストは未設定・未実行。全体ブロック2は完了。次はブロック3。

仕様07に明示がない画面の判断は、学習ノートの「なぜそうしたか」に書いた。主なものは、使える行だけにボタンを出すこと、期限を日本時間で `JST` と出すこと、やり直す前に確認すること、同時に開く欄を1件にすること、`expired` は開始APIで改めて始めること。

## 再接続の実サーバー確認（2026-11-10）

ユーザーが手元の docker compose 実Goサーバーで確認し、「できた」と報告した。「再接続」で原本と pending。「状態を確認する」でも pending のまま、完了ボタンは無い。新トークンの `GET /learning-records` は200。状態確認で confirmed と「置き換えを完了する」。完了を押したあと、新トークンは200、旧トークンは401。

2026-11-12に、同じサーバーでやり直しを確認し、全部できたと報告した。「再接続」で原本Aと pending。「やり直す」を許可すると原本Bに替わり、pending のまま完了ボタンは無い。`GET /learning-records` はAが401、Bが200。「状態を確認する」で confirmed と「置き換えを完了する」が出た。完了は押していない。

2026-11-12に、使えない行の409を確認した。別タブで失効した接続を最初のタブから「再接続」すると、欄は開かず、追加欄に同じ名前と案内が出て、新しいトークンは作られなかった。curlの `POST /connection-tokens/{id}/reconnections` は `HTTP/1.1 409 Conflict` と `{"error":"token_unavailable"}`。

2026-11-18に、期限切れ操作の新トークンは401、completeは409 `reconnection_conflict`、旧トークンの一覧は200を実サーバーで確認した。DBで `created_at` を25時間前、`expires_at` を1時間前へずらした。`state` は `pending` のまま。Issue #44、#45、#46 は閉じた。全体ブロック2は完了。次はブロック3。
