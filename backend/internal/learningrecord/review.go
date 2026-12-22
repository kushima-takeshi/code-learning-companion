package learningrecord

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const firstReviewDelay = 72 * time.Hour

var errReviewConflict = errors.New("learning record review conflict")
var errReviewEnded = errors.New("learning record review ended")

type dueReview struct {
	ID         string    `json:"id"`
	Theme      string    `json:"theme"`
	Repository string    `json:"repository,omitempty"`
	Stage      int       `json:"stage"`
	DueAt      time.Time `json:"due_at"`
}

type reviewStatus struct {
	Completed bool       `json:"completed"`
	Ended     bool       `json:"ended,omitempty"`
	Stage     int        `json:"stage,omitempty"`
	DueAt     *time.Time `json:"due_at,omitempty"`
	Due       *bool      `json:"due,omitempty"`
}

// nextReviewStage finds the first missing stage for the outer record.
const nextReviewStage = `
	SELECT candidate.stage
	FROM generate_series(1, 3) AS candidate(stage)
	WHERE NOT EXISTS (
		SELECT 1 FROM learning_record_reviews AS review
		WHERE review.learning_record_id = record.id AND review.stage = candidate.stage
	)
	ORDER BY candidate.stage
	LIMIT 1
`

const reviewDueAt = `record.created_at + CASE next.stage
	WHEN 1 THEN interval '72 hours'
	WHEN 2 THEN interval '336 hours'
	WHEN 3 THEN interval '720 hours'
END`

type reviewStatusQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) getReviewStatus(ctx context.Context, userID, recordID string) (reviewStatus, error) {
	return queryReviewStatus(ctx, s.db, userID, recordID, s.now())
}

func queryReviewStatus(ctx context.Context, db reviewStatusQuerier, userID, recordID string, now time.Time) (reviewStatus, error) {
	const query = `
		SELECT stage IS NULL, ended, COALESCE(stage, 0), due_at, due_at <= $3
		FROM (
			SELECT record.review_ended_at IS NOT NULL AS ended, next.stage, ` + reviewDueAt + ` AS due_at
			FROM learning_records AS record
			LEFT JOIN LATERAL (` + nextReviewStage + `) AS next ON true
			WHERE record.user_id = $1 AND record.id = $2
		) AS review
	`
	var status reviewStatus
	err := db.QueryRowContext(ctx, query, userID, recordID, now).
		Scan(&status.Completed, &status.Ended, &status.Stage, &status.DueAt, &status.Due)
	if err != nil {
		return reviewStatus{}, fmt.Errorf("get review status: %w", err)
	}
	return status, nil
}

func (s *Service) listDueReviews(ctx context.Context, userID string) (records []dueReview, err error) {
	now := s.now()
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, theme, repository, stage, due_at
		FROM (
			SELECT record.id, record.theme, record.repository, next.stage, `+reviewDueAt+` AS due_at
			FROM learning_records AS record
			CROSS JOIN LATERAL (`+nextReviewStage+`) AS next
			WHERE record.user_id = $1 AND record.created_at <= $2 AND record.review_ended_at IS NULL
		) AS reviews
		WHERE due_at <= $3
		ORDER BY due_at, id
	`, userID, now.Add(-firstReviewDelay), now)
	if err != nil {
		return nil, fmt.Errorf("list due reviews: %w", err)
	}
	defer func() { err = closeRows(rows, err) }()

	records = make([]dueReview, 0)
	for rows.Next() {
		var record dueReview
		if err := rows.Scan(&record.ID, &record.Theme, &record.Repository, &record.Stage, &record.DueAt); err != nil {
			return nil, fmt.Errorf("scan due review: %w", err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read due reviews: %w", err)
	}
	return records, nil
}

func (s *Service) saveReview(ctx context.Context, userID, recordID, result string, requestedStage int) (int, error) {
	// Insert only when the requested stage is the first missing stage.
	// A concurrent insert for that stage leaves this request with no saved row.
	const query = `
		WITH owned_record AS (
			SELECT id, user_id, review_ended_at IS NOT NULL AS ended FROM learning_records
			WHERE id = $1 AND user_id = $2
			FOR UPDATE
		), saved AS (
			INSERT INTO learning_record_reviews (learning_record_id, user_id, stage, result, saved_at)
			SELECT record.id, record.user_id, next.stage, $3, $4
			FROM owned_record AS record
			CROSS JOIN LATERAL (` + nextReviewStage + `) AS next
			WHERE NOT record.ended AND next.stage = $5
			ON CONFLICT (learning_record_id, stage) DO NOTHING
			RETURNING stage
		)
		SELECT COALESCE((SELECT stage FROM saved), 0), ended FROM owned_record
	`
	var stage int
	var ended bool
	if err := s.db.QueryRowContext(ctx, query, recordID, userID, result, s.now(), requestedStage).Scan(&stage, &ended); err != nil {
		return 0, fmt.Errorf("save review: %w", err)
	}
	if stage == 0 {
		if ended {
			return 0, errReviewEnded
		}
		return 0, errReviewConflict
	}
	return stage, nil
}
