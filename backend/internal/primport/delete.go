package primport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrStorageUnavailable means Storage is missing or at least one object delete failed.
// The snapshot row is left in place so the same request can be retried.
var ErrStorageUnavailable = errors.New("snapshot storage delete failed")

type snapshotFiles []struct {
	ContentKey string `json:"content_key"`
}

// Delete removes one owned snapshot. The owner row is locked first, Storage
// objects are deleted next, and the DB rows are deleted last.
func (s *Service) Delete(ctx context.Context, userID, snapshotID string) (err error) {
	defer func() {
		s.logDeleteError(snapshotID, err)
	}()

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin PR snapshot delete: %w", err)
	}
	defer tx.Rollback()

	keys, err := lockAndCollectSnapshotKeys(ctx, tx, userID, snapshotID)
	if err != nil {
		return err
	}
	if err := s.deleteObjects(ctx, snapshotID, keys); err != nil {
		return err
	}

	result, err := tx.ExecContext(ctx, `
		DELETE FROM pr_snapshots WHERE id = $1 AND user_id = $2
	`, snapshotID, userID)
	if err != nil {
		return fmt.Errorf("delete PR snapshot: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count deleted PR snapshots: %w", err)
	}
	if deleted != 1 {
		return ErrSnapshotNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit PR snapshot delete: %w", err)
	}
	return nil
}

func (s *Service) logDeleteError(snapshotID string, err error) {
	if err == nil || errors.Is(err, ErrSnapshotNotFound) || errors.Is(err, ErrStorageUnavailable) {
		return
	}
	s.printf("pr snapshot delete: snapshot %s: %v", snapshotID, err)
}

func lockAndCollectSnapshotKeys(ctx context.Context, tx *sql.Tx, userID, snapshotID string) ([]string, error) {
	var body, diff, files, commits, comments string
	var changed []byte
	err := tx.QueryRowContext(ctx, `
		SELECT body_key, diff_key, files_key, commits_key, review_comments_key, changed_files
		FROM pr_snapshots
		WHERE id = $1 AND user_id = $2
		FOR UPDATE
	`, snapshotID, userID).Scan(&body, &diff, &files, &commits, &comments, &changed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSnapshotNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lock PR snapshot for delete: %w", err)
	}

	seen := map[string]struct{}{}
	var keys []string
	add := func(key string) {
		if key == "" {
			return
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	add(body)
	add(diff)
	add(files)
	add(commits)
	add(comments)

	var stored snapshotFiles
	if err := json.Unmarshal(changed, &stored); err != nil {
		return nil, fmt.Errorf("decode PR snapshot files: %w", err)
	}
	for _, file := range stored {
		add(file.ContentKey)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT object_key FROM conversation_uploads
		WHERE pr_snapshot_id = $1 AND user_id = $2
	`, snapshotID, userID)
	if err != nil {
		return nil, fmt.Errorf("list conversation keys: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("scan conversation key: %w", err)
		}
		add(key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read conversation keys: %w", err)
	}
	return keys, nil
}

func (s *Service) deleteObjects(ctx context.Context, snapshotID string, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	if s.store == nil {
		s.printf("pr snapshot delete: snapshot %s storage is not configured", snapshotID)
		return fmt.Errorf("%w: storage is not configured", ErrStorageUnavailable)
	}
	var failed error
	for _, key := range keys {
		if err := s.store.Delete(ctx, key); err != nil {
			s.printf("pr snapshot delete: snapshot %s failed to delete object %q: %v", snapshotID, key, err)
			failed = fmt.Errorf("%w: %v", ErrStorageUnavailable, err)
		}
	}
	return failed
}
