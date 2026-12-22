package learningrecord

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestReviewSaveWaitsForReviewEndCommit(t *testing.T) {
	db := newIntegrationDB(t, reviewMigration)
	owner, id, now := listUser(t, db, 1), uuid.NewString(), time.Now()
	insertReviewRecord(t, db, id, owner, now)
	service := New(db)
	service.now = func() time.Time { return now }

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			t.Errorf("rollback: %v", err)
		}
	}()
	var endPID int
	if err := tx.QueryRowContext(ctx, "SELECT pg_backend_pid() FROM learning_records WHERE id = $1 FOR UPDATE", id).Scan(&endPID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE learning_records SET review_ended_at = $2 WHERE id = $1", id, now); err != nil {
		t.Fatal(err)
	}

	result := make(chan error, 1)
	go func() {
		_, err := service.saveReview(ctx, owner, id, "できた", 1)
		result <- err
	}()

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		err := db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM pg_stat_activity
				WHERE datname = current_database() AND $1 = ANY(pg_blocking_pids(pid))
			)
		`, endPID).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case err := <-result:
			t.Fatalf("save returned before review end committed: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
	select {
	case err := <-result:
		t.Fatalf("save returned while review end held the lock: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if !errors.Is(err, errReviewEnded) {
			t.Fatalf("save error = %v, want %v", err, errReviewEnded)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestReviewNotificationCandidatesExcludeEnded(t *testing.T) {
	db := newReviewNotificationDB(t)
	service := New(db)
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }
	owner := listUser(t, db, 1)
	verifiedNotificationEmail(t, db, owner, "owner@example.test", now, nil)
	first, second := uuid.NewString(), uuid.NewString()
	for _, id := range []string{first, second} {
		insertReviewRecord(t, db, id, owner, now.Add(-firstReviewDelay))
	}
	checkCount := func(want int) {
		t.Helper()
		candidates, err := service.listDueReviewNotifications(t.Context(), now, now.Format(time.DateOnly))
		if err != nil {
			t.Fatal(err)
		}
		if want == 0 {
			if len(candidates) != 0 {
				t.Fatalf("candidates = %+v, want none", candidates)
			}
		} else if len(candidates) != 1 || candidates[0] != (reviewNotification{userID: owner, dueCount: want}) {
			t.Fatalf("candidates = %+v, want count %d", candidates, want)
		}
	}
	checkCount(2)
	for i, id := range []string{first, second} {
		if _, err := service.setReviewEnded(t.Context(), owner, id, true); err != nil {
			t.Fatal(err)
		}
		checkCount(1 - i)
	}
}
