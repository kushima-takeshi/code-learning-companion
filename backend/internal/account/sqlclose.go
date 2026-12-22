package account

import (
	"database/sql"
	"errors"
)

// finishTx は defer から呼び、未完了の transaction を戻す。
// 成功結果は Rollback 失敗で変えない。理由は learningrecord/sqlclose.go の finishTx。
// DeleteAccount は Commit 後に Storage を消すので、ここで失敗を返すと削除済みなのに失敗応答になり得る。
func finishTx(tx *sql.Tx, err error) error {
	rbErr := tx.Rollback()
	if err != nil {
		return err
	}
	if rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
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
