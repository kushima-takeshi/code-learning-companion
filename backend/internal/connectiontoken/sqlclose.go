package connectiontoken

import (
	"database/sql"
	"errors"
)

// finishTx は未完了の transaction を戻す。Commit 済みの sql.ErrTxDone は成功扱いにする。
func finishTx(tx *sql.Tx, err error) error {
	rbErr := tx.Rollback()
	if err != nil {
		return err
	}
	if rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
		return rbErr
	}
	return nil
}

// closeRows は rows を閉じ、先に起きていた error を優先して返す。
func closeRows(rows *sql.Rows, err error) error {
	closeErr := rows.Close()
	if err != nil {
		return err
	}
	return closeErr
}
