package learningrecord

import (
	"context"
	"database/sql"
	"fmt"
)

// deleteLearningRecord removes the owner's learning record.
// Reviews disappear through ON DELETE CASCADE.
// The row lock is the same one saveReview and setReviewEnded take.
// A missing row, including another owner's row, is sql.ErrNoRows.
func (s *Service) deleteLearningRecord(ctx context.Context, userID, recordID string) (err error) {
	// Match setReviewEnded's Read Committed isolation. The shared row lock serializes writes.
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin learning record delete: %w", err)
	}
	defer func() { err = finishTx(tx, err) }()

	var id string
	err = tx.QueryRowContext(ctx, `
		SELECT id FROM learning_records
		WHERE id = $1 AND user_id = $2
		FOR UPDATE
	`, recordID, userID).Scan(&id)
	if err != nil {
		return fmt.Errorf("lock learning record for delete: %w", err)
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM learning_records WHERE id = $1 AND user_id = $2
	`, recordID, userID)
	if err != nil {
		return fmt.Errorf("delete learning record: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count deleted learning records: %w", err)
	}
	// The locked row should still exist. Report no matching row defensively if the count differs.
	if deleted != 1 {
		return sql.ErrNoRows
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit learning record delete: %w", err)
	}
	return nil
}
