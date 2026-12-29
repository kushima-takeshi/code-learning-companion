# 学習ノート

今のコードの振る舞いを、機能ごとに1ファイルで書く。節の順は [AGENTS.md](../../AGENTS.md) の「学習ノート」。用語は [用語集](glossary.md)。仕様は [07](../specs/07-agent-connection.md)。

| ノート | 目的 |
|---|---|
| [再接続の開始](reconnect-start.md) | 旧トークンから再接続を始める。使えない旧トークンの新規開始は拒否する |
| [再接続の状態取得](reconnect-status.md) | 再接続リクエストを、DBを変えずに表示する |
| [再接続の完了](reconnect-complete.md) | 確認済みの再接続で、旧トークンを失効する |
| [再接続のやり直し](reconnect-restart.md) | 期限内の未完了を捨て、置き換え先を発行し直す |
| [再接続の確認](reconnect-confirm.md) | 置き換え先の学習記録一覧の成功を、`confirmed` として残す |
| [接続一覧](token-list.md) | 本人の接続を返す。完了していない置き換え先は出さない |
| [定期整理の削除](token-cleanup.md) | 使用不能から30日を過ぎたトークンと、紐づく再接続行を消す |
| [接続画面](connection-screen.md) | ログイン後に接続を足し、見分け、失効する。原本は追加の直後だけ出す |
| [再接続の画面](reconnect-screen.md) | 使える接続の行の下で、再接続を始め、確認し、完了するかやり直す |
| [学習記録の一覧ツール](mcp-list.md) | stdioのMCPから、引数なしで学習記録の一覧を取る |
| [学習記録の保存ツール](mcp-save.md) | stdioのMCPから、確認済みの学習記録を保存する |
| [学習記録の詳細取得ツール](mcp-get.md) | stdioのMCPから、1件の学習記録の中身を取る |
| [Webセッションで学習記録を読む](web-learning-records.md) | アプリ画面用のAPIで本人の学習記録だけを一覧・詳細取得する |
| [学習履歴の一覧画面](learning-history-list.md) | ログイン後に本人の学習記録をリポジトリごとに見返す |
| [学習記録の詳細画面](learning-record-detail.md) | 保存した問題・回答・フィードバックを1件ずつ見返す |
| [復習期限一覧](web-due-reviews.md) | 本人の記録ごとに、次の未保存段階が期限を迎えていれば取得する |
| [復習期限一覧の画面](due-reviews-screen.md) | ホームで期限が来た記録を確認し、テーマから詳細を開く |
| [詳細画面で復習結果を保存する](review-result-screen.md) | 期限が来た復習の結果を保存し、ホームに戻る |
| [再開用の依頼文をコピーする](review-resume-copy.md) | 期限が来た記録の復習を別チャットで始める |
| [復習結果の保存](web-review-results.md) | 本人の記録に次の段階の結果を保存する |
| [復習の終了・再開](review-end.md) | 詳細で復習を終える・再開する。学習履歴に終了を表示する |
| [学習記録の削除](learning-record-delete.md) | 詳細で確認して本人の学習記録を物理削除し、復習結果も一緒に消す |
| [アカウント削除](account-delete.md) | 本人のアカウントを物理削除し、関連データと接続をまとめて消す |
| [取り込んだ公開PRの削除](pr-snapshot-delete.md) | 取り込んだ公開PRを1件消し、添付会話とStorageのファイルも消す。画面は未実装 |
| [アカウント削除の画面](account-delete-screen.md) | ホーム最下部でユーザー名を確認して退会し、未ログインのホームに完了を出す |
| [PlaywrightのE2E](playwright-review-e2e.md) | 詳細の終了・再開、学習記録の削除、アカウント削除を、実スタックのブラウザで一度通す |
| [復習のメール通知](review-notification-log.md) | 期限到来件数とリンクを本人の確認済みアドレスへSMTPで送り、成功した日をユーザーごとに記録する |
| [復習通知メールの登録・確認と配信停止](review-notification-email.md) | 24時間有効のリンクで宛先を確認し、日次メールの停止・再開を保存する |
| [復習通知メールの設定画面](notification-email-settings.md) | ホームで宛先を登録・再送し、確認結果を表示して日次配信を切り替える |

説明を足すときは、当たるノートの節へ織り込む。末尾へ経緯を足さない。今のコードと合わない説明は消さず `docs/archive/` へ移し、ここからリンクする。

分けた前の1本は [再接続の学習ノート（分割前）](../archive/learning-reconnect-before-split-2026-11-06.md)。[PR #33](https://github.com/kushima-takeshi/code-learning-companion/pull/33) で入り、PR #35 と PR #37 の説明が末尾に足されていた。履歴であり、今の振る舞いの正本ではない。
