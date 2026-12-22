package account

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
)

// ErrUnauthorized means the locked user row is already gone.
var ErrUnauthorized = errors.New("account unauthorized")

// ObjectStore deletes one stored object. A nil store skips Storage deletion.
type ObjectStore interface {
	Delete(ctx context.Context, key string) error
}

type Service struct {
	db      *sql.DB
	objects ObjectStore
	logf    func(string, ...any)
}

func New(db *sql.DB, objects ObjectStore) *Service {
	return &Service{db: db, objects: objects, logf: log.Printf}
}

type snapshotFiles []struct {
	ContentKey string `json:"content_key"`
}

// DeleteAccount locks the user, collects Storage keys, and physically deletes the user.
// Related rows disappear through ON DELETE CASCADE. Storage deletion runs after commit.
func (s *Service) DeleteAccount(ctx context.Context, userID string) (err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin account delete: %w", err)
	}
	defer func() { err = finishTx(tx, err) }()

	var lockedID string
	err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE id = $1 FOR UPDATE", userID).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUnauthorized
	}
	if err != nil {
		return fmt.Errorf("lock account for delete: %w", err)
	}

	keys, err := collectObjectKeys(ctx, tx, userID)
	if err != nil {
		return err
	}

	result, err := tx.ExecContext(ctx, "DELETE FROM users WHERE id = $1", userID)
	if err != nil {
		return fmt.Errorf("delete account: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count deleted accounts: %w", err)
	}
	if deleted != 1 {
		return ErrUnauthorized
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit account delete: %w", err)
	}

	s.deleteObjects(ctx, keys)
	return nil
}

func collectObjectKeys(ctx context.Context, tx *sql.Tx, userID string) (keys []string, err error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT body_key, diff_key, files_key, commits_key, review_comments_key, changed_files
		FROM pr_snapshots WHERE user_id = $1
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list PR snapshot keys: %w", err)
	}
	defer func() { err = closeRows(rows, err) }()

	seen := map[string]struct{}{}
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

	for rows.Next() {
		var body, diff, files, commits, comments string
		var changed []byte
		if err := rows.Scan(&body, &diff, &files, &commits, &comments, &changed); err != nil {
			return nil, fmt.Errorf("scan PR snapshot keys: %w", err)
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
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read PR snapshot keys: %w", err)
	}

	convRows, err := tx.QueryContext(ctx, `
		SELECT object_key FROM conversation_uploads WHERE user_id = $1
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list conversation keys: %w", err)
	}
	defer func() { err = closeRows(convRows, err) }()
	for convRows.Next() {
		var key string
		if err := convRows.Scan(&key); err != nil {
			return nil, fmt.Errorf("scan conversation key: %w", err)
		}
		add(key)
	}
	if err := convRows.Err(); err != nil {
		return nil, fmt.Errorf("read conversation keys: %w", err)
	}
	return keys, nil
}

func (s *Service) deleteObjects(ctx context.Context, keys []string) {
	if len(keys) == 0 {
		return
	}
	if s.objects == nil {
		s.logf("account delete: storage is not configured; leftover objects may remain")
		return
	}
	for _, key := range keys {
		if err := s.objects.Delete(ctx, key); err != nil {
			s.logf("account delete: failed to delete object %q: %v", key, err)
		}
	}
}
