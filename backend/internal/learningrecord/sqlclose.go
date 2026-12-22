package learningrecord

import (
	"database/sql"
	"errors"
)

// finishTx は defer から呼び、未完了の transaction を戻す。
// 呼び出し側がすでに error なら、その error を優先する。
// Commit 済みの Rollback は sql.ErrTxDone になるので成功扱いにする。
//
// 判断(2026-12-22): 成功している処理の結果は、Rollback の失敗で変えない。
// 理由: Commit のあとで Storage 削除など後始末をする処理があり、ここで失敗を返すと
// DB 上は成功済みなのに呼び出し元が失敗と見なし得る。未 Commit で処理自体は成功し、
// Rollback だけが失敗した場合も、従来の defer tx.Rollback() と同じく成功のままにする。
// 却下案: 元の error が無いときの Rollback 失敗を、常に呼び出し元へ返す。
//
// 同じ関数を account / connectiontoken / primport にも置く。
// 判断(2026-12-22): 既存パッケージは互いに依存しておらず、今回の lint 対応で
// 新しい共通 internal パッケージは作らない。
func finishTx(tx *sql.Tx, err error) error {
	rbErr := tx.Rollback()
	if err != nil {
		return err
	}
	if rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
		// 成功結果は変えない。Rollback 自体は実行済み。
		return err
	}
	return err
}

// closeRows は rows を閉じ、先に起きていた error を優先して返す。
func closeRows(rows *sql.Rows, err error) error {
	closeErr := rows.Close()
	if err != nil {
		return err
	}
	return closeErr
}
