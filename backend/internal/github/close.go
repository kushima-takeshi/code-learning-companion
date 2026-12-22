package github

import "io"

// closeBody は応答 Body を閉じ、先に起きていた error を優先して返す。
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
