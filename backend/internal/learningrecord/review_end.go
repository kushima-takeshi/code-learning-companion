package learningrecord

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

func (s *Service) setReviewEnded(ctx context.Context, userID, recordID string, ended bool) (status reviewStatus, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return reviewStatus{}, fmt.Errorf("begin review end: %w", err)
	}
	defer func() { err = finishTx(tx, err) }()

	var wasEnded bool
	err = tx.QueryRowContext(ctx, `
		SELECT review_ended_at IS NOT NULL FROM learning_records
		WHERE id = $1 AND user_id = $2 FOR UPDATE
	`, recordID, userID).Scan(&wasEnded)
	if err != nil {
		return reviewStatus{}, fmt.Errorf("lock learning record for review end: %w", err)
	}
	now := s.now()
	if wasEnded != ended {
		var endedAt *time.Time
		if ended {
			endedAt = &now
		}
		_, err := tx.ExecContext(ctx, `
			UPDATE learning_records SET review_ended_at = $3 WHERE id = $1 AND user_id = $2
		`, recordID, userID, endedAt)
		if err != nil {
			return reviewStatus{}, fmt.Errorf("update review end: %w", err)
		}
	}

	status, err = queryReviewStatus(ctx, tx, userID, recordID, now)
	if err != nil {
		return reviewStatus{}, err
	}
	if err := tx.Commit(); err != nil {
		return reviewStatus{}, fmt.Errorf("commit review end: %w", err)
	}
	return status, nil
}
