package github

import "io"

// closeBody は応答 Body を閉じ、先に起きていた error を優先して返す。
//
// 判断(2026-12-22): 読み取りに成功したあとの Close 失敗も ErrGitHubUnavailable にする。
// 理由: このパッケージの GitHub API 失敗は、呼び出し側へ ErrGitHubUnavailable で返す。
// Close 失敗は接続の後始末が完了していないことを示すので、同じ扱いにする。
// 却下案: Close 失敗を無視して読み取り結果を返す。
// auth/github.go は FetchGitHubUser が最初から fmt.Errorf の説明文を返すので、
// Close 失敗も同じ形で包む。こちらは sentinel にそろえる。
func closeBody(body io.Closer, err error) error {
	closeErr := body.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return ErrGitHubUnavailable
	}
	return nil
}
