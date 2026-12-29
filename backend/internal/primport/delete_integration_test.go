package primport

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kushima-takeshi/code-learning-companion/backend/internal/account"
	"github.com/kushima-takeshi/code-learning-companion/backend/internal/auth"
	"github.com/kushima-takeshi/code-learning-companion/backend/internal/config"
	"github.com/kushima-takeshi/code-learning-companion/backend/internal/storage"
)

const (
	snapshotDeleteOrigin = "https://app.example"
	snapshotOtherOrigin  = "https://other.example"
)

var snapshotDeleteMigrations = []string{
	"000002_auth.up.sql",
	"000003_pr_import.up.sql",
	"000004_learning_records.up.sql",
}

type deleteStore struct {
	mu       sync.Mutex
	objects  map[string]struct{}
	deleted  []string
	failKey  string
	failKeys map[string]error
}

func (s *deleteStore) Put(context.Context, string, io.Reader, string) error {
	return errors.New("put is unused")
}

func (s *deleteStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleted = append(s.deleted, key)
	if err, ok := s.failKeys[key]; ok {
		return err
	}
	if s.failKey != "" && key == s.failKey {
		return errors.New("s3 unavailable")
	}
	delete(s.objects, key)
	return nil
}

func (s *deleteStore) deletedKeys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.deleted...)
}

func (s *deleteStore) has(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.objects[key]
	return ok
}

type deleteApp struct {
	db      *sql.DB
	mux     http.Handler
	store   *deleteStore
	service *Service
}

func TestDeletePRSnapshotHTTPIntegration(t *testing.T) {
	app := newDeleteApp(t, true)
	now := time.Now().UTC()
	owner := insertDeleteUser(t, app.db, 11, "owner")
	other := insertDeleteUser(t, app.db, 22, "other")
	cookie := insertDeleteSession(t, app.db, owner, now.Add(time.Hour))
	otherCookie := insertDeleteSession(t, app.db, other, now.Add(time.Hour))

	keptID, keptKeys := insertDeleteSnapshot(t, app.db, app.store, owner, "kept", 1)
	deletedID, deletedKeys := insertDeleteSnapshot(t, app.db, app.store, owner, "gone", 1)
	otherID, otherKeys := insertDeleteSnapshot(t, app.db, app.store, other, "other", 1)
	ownerRecord := insertDeleteLearningRecord(t, app.db, owner, now)
	otherRecord := insertDeleteLearningRecord(t, app.db, other, now)

	t.Run("no_session", func(t *testing.T) {
		checkDeleteError(t, postSnapshotDelete(app.mux, deletedID, snapshotDeleteOrigin, "", nil), http.StatusUnauthorized, "unauthorized")
	})
	t.Run("bearer_without_session", func(t *testing.T) {
		checkDeleteError(t, postSnapshotDelete(app.mux, deletedID, snapshotDeleteOrigin, "token", nil), http.StatusUnauthorized, "unauthorized")
	})
	t.Run("cross_origin", func(t *testing.T) {
		checkDeleteError(t, postSnapshotDelete(app.mux, deletedID, snapshotOtherOrigin, "", cookie), http.StatusForbidden, "cross_origin_forbidden")
		if countDeleteRows(t, app.db, "pr_snapshots", "id", deletedID) != 1 {
			t.Fatal("cross-origin delete must keep the snapshot")
		}
	})
	t.Run("invalid_id", func(t *testing.T) {
		checkDeleteError(t, postSnapshotDelete(app.mux, "bad-id", snapshotDeleteOrigin, "", cookie), http.StatusBadRequest, "invalid_snapshot_id")
	})
	t.Run("other_owner", func(t *testing.T) {
		checkDeleteError(t, postSnapshotDelete(app.mux, otherID, snapshotDeleteOrigin, "", cookie), http.StatusNotFound, "snapshot_not_found")
	})
	t.Run("missing_snapshot", func(t *testing.T) {
		checkDeleteError(t, postSnapshotDelete(app.mux, uuid.NewString(), snapshotDeleteOrigin, "", cookie), http.StatusNotFound, "snapshot_not_found")
	})
	if countDeleteRows(t, app.db, "pr_snapshots", "id", deletedID) != 1 ||
		countDeleteRows(t, app.db, "conversation_uploads", "pr_snapshot_id", deletedID) != 1 ||
		countDeleteRows(t, app.db, "pr_snapshots", "id", otherID) != 1 {
		t.Fatal("rejected deletes changed stored rows")
	}
	if keys := app.store.deletedKeys(); len(keys) != 0 {
		t.Fatalf("rejected requests called Storage.Delete for keys %q", keys)
	}
	for _, key := range append(deletedKeys, otherKeys...) {
		if !app.store.has(key) {
			t.Fatalf("Storage object %q missing after rejected deletes", key)
		}
	}

	t.Run("delete_own_snapshot", func(t *testing.T) {
		checkDeleteNoContent(t, postSnapshotDelete(app.mux, deletedID, snapshotDeleteOrigin, "", cookie))
	})
	if countDeleteRows(t, app.db, "pr_snapshots", "id", deletedID) != 0 ||
		countDeleteRows(t, app.db, "conversation_uploads", "pr_snapshot_id", deletedID) != 0 {
		t.Fatal("delete must remove the snapshot and its conversation")
	}
	if countDeleteRows(t, app.db, "pr_snapshots", "id", keptID) != 1 ||
		countDeleteRows(t, app.db, "conversation_uploads", "pr_snapshot_id", keptID) != 1 ||
		countDeleteRows(t, app.db, "pr_snapshots", "id", otherID) != 1 ||
		countDeleteRows(t, app.db, "learning_records", "id", ownerRecord) != 1 ||
		countDeleteRows(t, app.db, "learning_records", "id", otherRecord) != 1 {
		t.Fatal("delete removed another snapshot or a learning record")
	}
	deleted := map[string]bool{}
	for _, key := range app.store.deletedKeys() {
		deleted[key] = true
	}
	for _, key := range deletedKeys {
		if !deleted[key] || app.store.has(key) {
			t.Fatalf("deleted snapshot key %q remained: deleted=%v", key, app.store.deletedKeys())
		}
	}
	for _, key := range append(keptKeys, otherKeys...) {
		if deleted[key] || !app.store.has(key) {
			t.Fatalf("kept object %q was deleted", key)
		}
	}

	t.Run("list_omits_deleted", func(t *testing.T) {
		ids := listedSnapshotIDs(t, app.mux, cookie)
		if ids[deletedID] || !ids[keptID] || ids[otherID] {
			t.Fatalf("list = %v", ids)
		}
	})
	t.Run("get_missing", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/pr-snapshots/"+deletedID, nil)
		req.AddCookie(cookie)
		res := httptest.NewRecorder()
		app.mux.ServeHTTP(res, req)
		if res.Code != http.StatusNotFound || !strings.Contains(res.Body.String(), "snapshot_not_found") {
			t.Fatalf("get after delete = %d %s", res.Code, res.Body)
		}
	})
	t.Run("delete_twice", func(t *testing.T) {
		checkDeleteError(t, postSnapshotDelete(app.mux, deletedID, snapshotDeleteOrigin, "", cookie), http.StatusNotFound, "snapshot_not_found")
	})
	t.Run("other_snapshot_remains", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/pr-snapshots/"+otherID, nil)
		req.AddCookie(otherCookie)
		res := httptest.NewRecorder()
		app.mux.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("other snapshot = %d %s", res.Code, res.Body)
		}
	})
}

func TestDeletePRSnapshotSkipsEmptyAndDuplicateKeys(t *testing.T) {
	app := newDeleteApp(t, true)
	owner := insertDeleteUser(t, app.db, 30, "owner")
	cookie := insertDeleteSession(t, app.db, owner, time.Now().Add(time.Hour))
	id, want := insertDeleteSnapshot(t, app.db, app.store, owner, "shared", 1)
	if _, err := app.db.Exec(`
		UPDATE pr_snapshots
		SET changed_files = changed_files || jsonb_build_array(
			jsonb_build_object('content_key', ''),
			jsonb_build_object('content_key', body_key)
		)
		WHERE id = $1
	`, id); err != nil {
		t.Fatal(err)
	}

	checkDeleteNoContent(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie))
	got := app.store.deletedKeys()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("deleted keys = %q, want %q", got, want)
	}
}

func TestDeletePRSnapshotStorageFailureKeepsRowAndRetries(t *testing.T) {
	app := newDeleteApp(t, true)
	owner := insertDeleteUser(t, app.db, 31, "owner")
	cookie := insertDeleteSession(t, app.db, owner, time.Now().Add(time.Hour))
	id, keys := insertDeleteSnapshot(t, app.db, app.store, owner, "fail", 1)
	app.store.failKey = keys[0]

	checkDeleteError(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie), http.StatusInternalServerError, "internal_error")
	if countDeleteRows(t, app.db, "pr_snapshots", "id", id) != 1 ||
		countDeleteRows(t, app.db, "conversation_uploads", "pr_snapshot_id", id) != 1 {
		t.Fatal("storage failure must keep the snapshot and conversation")
	}

	if !app.store.has(keys[0]) {
		t.Fatalf("failed object %q must remain", keys[0])
	}
	for _, key := range keys[1:] {
		if app.store.has(key) {
			t.Fatalf("storage failure on %q left object %q", keys[0], key)
		}
	}

	app.store.failKey = ""
	checkDeleteNoContent(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie))
	if countDeleteRows(t, app.db, "pr_snapshots", "id", id) != 0 {
		t.Fatal("retry after storage recovery must delete the snapshot")
	}
	for _, key := range keys {
		if app.store.has(key) {
			t.Fatalf("retry left object %q", key)
		}
	}
}

func TestDeletePRSnapshotWithoutStorageKeepsRow(t *testing.T) {
	app := newDeleteApp(t, false)
	owner := insertDeleteUser(t, app.db, 32, "owner")
	cookie := insertDeleteSession(t, app.db, owner, time.Now().Add(time.Hour))
	id, _ := insertDeleteSnapshot(t, app.db, nil, owner, "nostore", 1)

	checkDeleteError(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie), http.StatusInternalServerError, "internal_error")
	if countDeleteRows(t, app.db, "pr_snapshots", "id", id) != 1 {
		t.Fatal("missing storage must keep the snapshot")
	}
}

func TestDeletePRSnapshotStorageFailureLogsEachKey(t *testing.T) {
	app := newDeleteApp(t, true)
	owner := insertDeleteUser(t, app.db, 37, "owner")
	cookie := insertDeleteSession(t, app.db, owner, time.Now().Add(time.Hour))
	id, keys := insertDeleteSnapshot(t, app.db, app.store, owner, "logfail", 1)
	app.store.failKeys = map[string]error{
		keys[0]: errors.New("body delete failed"),
		keys[6]: errors.New("conversation delete failed"),
	}
	logs := captureDeleteLogs(app)

	checkDeleteError(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie), http.StatusInternalServerError, "internal_error")
	got := logs.String()
	for _, want := range []string{
		"pr snapshot delete: snapshot " + id + " failed to delete object \"" + keys[0] + "\": body delete failed",
		"pr snapshot delete: snapshot " + id + " failed to delete object \"" + keys[6] + "\": conversation delete failed",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("storage failure log = %q, want %q", got, want)
		}
	}
	if strings.Contains(got, cookie.Value) {
		t.Fatal("storage failure log must not include the session cookie")
	}
}

func TestDeletePRSnapshotWithoutStorageLogsCause(t *testing.T) {
	app := newDeleteApp(t, false)
	owner := insertDeleteUser(t, app.db, 38, "owner")
	cookie := insertDeleteSession(t, app.db, owner, time.Now().Add(time.Hour))
	id, _ := insertDeleteSnapshot(t, app.db, nil, owner, "lognostore", 1)
	logs := captureDeleteLogs(app)

	checkDeleteError(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie), http.StatusInternalServerError, "internal_error")
	want := "pr snapshot delete: snapshot " + id + " storage is not configured"
	if !strings.Contains(logs.String(), want) {
		t.Fatalf("missing storage log = %q, want %q", logs.String(), want)
	}
}

func TestDeletePRSnapshotDatabaseFailureLogsCause(t *testing.T) {
	app := newDeleteApp(t, true)
	owner := insertDeleteUser(t, app.db, 39, "owner")
	cookie := insertDeleteSession(t, app.db, owner, time.Now().Add(time.Hour))
	id, _ := insertDeleteSnapshot(t, app.db, app.store, owner, "logdb", 1)
	if _, err := app.db.Exec(`
		CREATE FUNCTION fail_snapshot_delete_log() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION 'injected snapshot delete failure';
		END;
		$$;
		CREATE TRIGGER fail_snapshot_delete_log
		BEFORE DELETE ON pr_snapshots
		FOR EACH ROW
		EXECUTE FUNCTION fail_snapshot_delete_log();
	`); err != nil {
		t.Fatal(err)
	}
	logs := captureDeleteLogs(app)

	checkDeleteError(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie), http.StatusInternalServerError, "internal_error")
	got := logs.String()
	if !strings.Contains(got, "pr snapshot delete: snapshot "+id+":") ||
		!strings.Contains(got, "delete PR snapshot") ||
		!strings.Contains(got, "injected snapshot delete failure") {
		t.Fatalf("database failure log = %q", got)
	}
	if strings.Contains(got, "failed to delete object") {
		t.Fatalf("database failure was logged as a storage failure: %q", got)
	}
	if strings.Contains(got, cookie.Value) {
		t.Fatal("database failure log must not include the session cookie")
	}
}

func TestDeletePRSnapshotExpectedResponsesDoNotLog(t *testing.T) {
	app := newDeleteApp(t, true)
	owner := insertDeleteUser(t, app.db, 40, "owner")
	cookie := insertDeleteSession(t, app.db, owner, time.Now().Add(time.Hour))
	id, _ := insertDeleteSnapshot(t, app.db, app.store, owner, "nolog", 1)
	logs := captureDeleteLogs(app)

	checkDeleteError(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", nil), http.StatusUnauthorized, "unauthorized")
	checkDeleteError(t, postSnapshotDelete(app.mux, id, snapshotOtherOrigin, "", cookie), http.StatusForbidden, "cross_origin_forbidden")
	checkDeleteError(t, postSnapshotDelete(app.mux, "bad-id", snapshotDeleteOrigin, "", cookie), http.StatusBadRequest, "invalid_snapshot_id")
	checkDeleteError(t, postSnapshotDelete(app.mux, uuid.NewString(), snapshotDeleteOrigin, "", cookie), http.StatusNotFound, "snapshot_not_found")
	checkDeleteNoContent(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie))
	if logs.Len() != 0 {
		t.Fatalf("expected responses wrote logs: %q", logs.String())
	}
}

func captureDeleteLogs(app *deleteApp) *bytes.Buffer {
	var logs bytes.Buffer
	app.service.logf = log.New(&logs, "", 0).Printf
	return &logs
}

func TestDeletePRSnapshotRetriesWhenObjectsAreAlreadyGone(t *testing.T) {
	app := newDeleteApp(t, true)
	owner := insertDeleteUser(t, app.db, 33, "owner")
	cookie := insertDeleteSession(t, app.db, owner, time.Now().Add(time.Hour))
	id, keys := insertDeleteSnapshot(t, app.db, app.store, owner, "missing", 1)
	for _, key := range keys {
		if err := app.store.Delete(t.Context(), key); err != nil {
			t.Fatal(err)
		}
	}

	checkDeleteNoContent(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie))
	if countDeleteRows(t, app.db, "pr_snapshots", "id", id) != 0 {
		t.Fatal("delete must finish when Storage objects are already gone")
	}
}

func TestDeletePRSnapshotRetriesAfterDatabaseFailure(t *testing.T) {
	app := newDeleteApp(t, true)
	owner := insertDeleteUser(t, app.db, 34, "owner")
	cookie := insertDeleteSession(t, app.db, owner, time.Now().Add(time.Hour))
	id, keys := insertDeleteSnapshot(t, app.db, app.store, owner, "dbfail", 1)
	if _, err := app.db.Exec(`
		CREATE FUNCTION fail_snapshot_delete() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION 'injected snapshot delete failure';
		END;
		$$;
		CREATE TRIGGER fail_snapshot_delete
		BEFORE DELETE ON pr_snapshots
		FOR EACH ROW
		EXECUTE FUNCTION fail_snapshot_delete();
	`); err != nil {
		t.Fatal(err)
	}

	checkDeleteError(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie), http.StatusInternalServerError, "internal_error")
	if countDeleteRows(t, app.db, "pr_snapshots", "id", id) != 1 {
		t.Fatal("database failure must keep the snapshot row")
	}
	for _, key := range keys {
		if app.store.has(key) {
			t.Fatalf("storage object %q should already be gone after the failed DB delete", key)
		}
	}

	if _, err := app.db.Exec(`DROP TRIGGER fail_snapshot_delete ON pr_snapshots`); err != nil {
		t.Fatal(err)
	}
	checkDeleteNoContent(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie))
	if countDeleteRows(t, app.db, "pr_snapshots", "id", id) != 0 {
		t.Fatal("retry after database recovery must delete the snapshot")
	}
}

func TestDeletePRSnapshotBrokenChangedFilesKeepsRowAndStorage(t *testing.T) {
	app := newDeleteApp(t, true)
	owner := insertDeleteUser(t, app.db, 35, "owner")
	cookie := insertDeleteSession(t, app.db, owner, time.Now().Add(time.Hour))
	id, keys := insertDeleteSnapshot(t, app.db, app.store, owner, "broken", 1)
	if _, err := app.db.Exec(`
		UPDATE pr_snapshots SET changed_files = '{"broken":true}'::jsonb WHERE id = $1
	`, id); err != nil {
		t.Fatal(err)
	}

	checkDeleteError(t, postSnapshotDelete(app.mux, id, snapshotDeleteOrigin, "", cookie), http.StatusInternalServerError, "internal_error")
	if countDeleteRows(t, app.db, "pr_snapshots", "id", id) != 1 ||
		countDeleteRows(t, app.db, "conversation_uploads", "pr_snapshot_id", id) != 1 {
		t.Fatal("broken changed_files must keep the snapshot and conversation")
	}
	if deleted := app.store.deletedKeys(); len(deleted) != 0 {
		t.Fatalf("unexpected Storage.Delete calls for broken changed_files: %v", deleted)
	}
	for _, key := range keys {
		if !app.store.has(key) {
			t.Fatalf("broken changed_files must keep storage object %q", key)
		}
	}
}

func TestDeletePRSnapshotConcurrentDeletes(t *testing.T) {
	app := newDeleteApp(t, true)
	owner := insertDeleteUser(t, app.db, 41, "owner")
	cookie := insertDeleteSession(t, app.db, owner, time.Now().Add(time.Hour))
	id, _ := insertDeleteSnapshot(t, app.db, app.store, owner, "race", 1)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		app.mux.ServeHTTP(w, r.WithContext(ctx))
	})
	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var blockerPID int
	if err := tx.QueryRowContext(ctx, `
		SELECT pg_backend_pid() FROM pr_snapshots WHERE id = $1 AND user_id = $2 FOR UPDATE
	`, id, owner).Scan(&blockerPID); err != nil {
		t.Fatal(err)
	}

	first := make(chan *httptest.ResponseRecorder, 1)
	second := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- postSnapshotDelete(handler, id, snapshotDeleteOrigin, "", cookie) }()
	firstPID, query := waitUntilDeleteBlocked(t, ctx, app.db, blockerPID, first)
	if !strings.Contains(strings.ToUpper(query), "FOR UPDATE") {
		t.Fatalf("first delete must wait on SELECT FOR UPDATE, got %q", query)
	}
	go func() { second <- postSnapshotDelete(handler, id, snapshotDeleteOrigin, "", cookie) }()
	waitUntilDeleteBlocked(t, ctx, app.db, firstPID, second)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	codes := []int{recvDelete(t, ctx, first).Code, recvDelete(t, ctx, second).Code}
	if !((codes[0] == http.StatusNoContent && codes[1] == http.StatusNotFound) ||
		(codes[0] == http.StatusNotFound && codes[1] == http.StatusNoContent)) {
		t.Fatalf("concurrent deletes = %v", codes)
	}
	if countDeleteRows(t, app.db, "pr_snapshots", "id", id) != 0 {
		t.Fatal("concurrent deletes must leave no snapshot row")
	}
}

func TestDeletePRSnapshotWithAccountDeleteDoesNotDeadlock(t *testing.T) {
	db := newDeleteDB(t, append(snapshotDeleteMigrations,
		"000005_connection_tokens.up.sql",
		"000006_connection_reconnections.up.sql",
		"000007_learning_record_repository.up.sql",
		"000008_learning_record_reviews.up.sql",
		"000009_review_notification_days.up.sql",
		"000010_review_notification_emails.up.sql",
		"000011_review_notification_unsubscribe.up.sql",
		"000012_learning_record_review_ended.up.sql",
		"000013_connection_reconnections_cascade.up.sql",
	)...)
	store := &deleteStore{objects: map[string]struct{}{}}
	login := auth.NewHandler(config.Config{CORSOrigin: snapshotDeleteOrigin}, auth.NewStore(db))
	mux := http.NewServeMux()
	handler := NewHandler(&Service{db: db, store: store})
	mux.Handle("GET /pr-snapshots", login.RequireAuth(http.HandlerFunc(handler.List)))
	mux.Handle("GET /pr-snapshots/{id}", login.RequireAuth(http.HandlerFunc(handler.Get)))
	if err := handler.RegisterDeleteRoute(mux, login.RequireAPIAuth, snapshotDeleteOrigin); err != nil {
		t.Fatal(err)
	}
	if err := account.NewHandler(account.New(db, store)).RegisterRoutes(mux, login.RequireAPIAuth, snapshotDeleteOrigin); err != nil {
		t.Fatal(err)
	}

	owner := insertDeleteUser(t, db, 51, "owner")
	cookie := insertDeleteSession(t, db, owner, time.Now().Add(time.Hour))
	id, _ := insertDeleteSnapshot(t, db, store, owner, "account", 1)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	snapshotRes := make(chan *httptest.ResponseRecorder, 1)
	accountRes := make(chan *httptest.ResponseRecorder, 1)
	wg.Add(2)
	go func() {
		defer wg.Done()
		snapshotRes <- postSnapshotDelete(mux, id, snapshotDeleteOrigin, "", cookie)
	}()
	go func() {
		defer wg.Done()
		req := httptest.NewRequest(http.MethodPost, "/web/account/delete", nil)
		req.Header.Set("Origin", snapshotDeleteOrigin)
		req.AddCookie(cookie)
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		accountRes <- res
	}()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("snapshot delete and account delete deadlocked")
	}

	snap := recvDelete(t, ctx, snapshotRes)
	acc := recvDelete(t, ctx, accountRes)
	if acc.Code != http.StatusNoContent {
		t.Fatalf("account delete = %d %s", acc.Code, acc.Body)
	}
	if snap.Code != http.StatusNoContent && snap.Code != http.StatusNotFound && snap.Code != http.StatusUnauthorized {
		t.Fatalf("snapshot delete during account delete = %d %s", snap.Code, snap.Body)
	}
	if countDeleteRows(t, db, "users", "id", owner) != 0 ||
		countDeleteRows(t, db, "pr_snapshots", "id", id) != 0 {
		t.Fatal("overlapping deletes must leave neither the user nor the snapshot")
	}
}

func TestDeletePRSnapshotMinIOMissingObjectRetry(t *testing.T) {
	endpoint := os.Getenv("PRIMPORT_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("MinIO endpoint is not set")
	}
	accessKey := os.Getenv("PRIMPORT_TEST_S3_ACCESS_KEY")
	secretKey := os.Getenv("PRIMPORT_TEST_S3_SECRET_KEY")
	if accessKey == "" || secretKey == "" {
		t.Fatal("PRIMPORT_TEST_S3_ACCESS_KEY and PRIMPORT_TEST_S3_SECRET_KEY are required")
	}

	db := newDeleteDB(t, snapshotDeleteMigrations...)
	bucket := "pr-delete-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	store := storage.New(endpoint, accessKey, secretKey, bucket)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := store.EnsureBucket(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = store.Delete(cleanupCtx, "cleanup")
	})

	login := auth.NewHandler(config.Config{CORSOrigin: snapshotDeleteOrigin}, auth.NewStore(db))
	mux := http.NewServeMux()
	handler := NewHandler(&Service{db: db, store: store})
	if err := handler.RegisterDeleteRoute(mux, login.RequireAPIAuth, snapshotDeleteOrigin); err != nil {
		t.Fatal(err)
	}

	owner := insertDeleteUser(t, db, 61, "owner")
	cookie := insertDeleteSession(t, db, owner, time.Now().Add(time.Hour))
	id, keys := insertDeleteSnapshot(t, db, nil, owner, "minio", 1)
	for _, key := range keys {
		if err := store.Put(ctx, key, strings.NewReader(key), "text/plain"); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Delete(ctx, keys[0]); err != nil {
		t.Fatal(err)
	}

	checkDeleteNoContent(t, postSnapshotDelete(mux, id, snapshotDeleteOrigin, "", cookie))
	if countDeleteRows(t, db, "pr_snapshots", "id", id) != 0 {
		t.Fatal("MinIO retry must delete the snapshot row")
	}
	client := s3.NewFromConfig(aws.Config{
		Region: "us-east-1", Credentials: credentials.NewStaticCredentialsProvider(accessKey, secretKey, ""),
	}, func(o *s3.Options) { o.BaseEndpoint = aws.String(endpoint); o.UsePathStyle = true })
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := client.DeleteBucket(cleanupCtx, &s3.DeleteBucketInput{Bucket: aws.String(bucket)}); err != nil {
			t.Errorf("delete test bucket: %v", err)
		}
	})
	for _, key := range keys {
		_, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		var apiErr smithy.APIError
		if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "NotFound" {
			t.Fatalf("object %q after delete: %v", key, err)
		}
	}
}

func TestDeleteRouteRejectsInvalidTrustedOrigin(t *testing.T) {
	mux := http.NewServeMux()
	login := auth.NewHandler(config.Config{}, nil)
	if err := NewHandler(&Service{}).RegisterDeleteRoute(mux, login.RequireAPIAuth, "https://app.example/path"); err == nil {
		t.Fatal("trusted origin must not contain a path")
	}
}

func newDeleteApp(t *testing.T, withStore bool) *deleteApp {
	t.Helper()
	db := newDeleteDB(t, snapshotDeleteMigrations...)
	store := &deleteStore{objects: map[string]struct{}{}}
	service := &Service{db: db}
	if withStore {
		service.store = store
	}
	login := auth.NewHandler(config.Config{CORSOrigin: snapshotDeleteOrigin}, auth.NewStore(db))
	mux := http.NewServeMux()
	handler := NewHandler(service)
	mux.Handle("GET /pr-snapshots", login.RequireAuth(http.HandlerFunc(handler.List)))
	mux.Handle("GET /pr-snapshots/{id}", login.RequireAuth(http.HandlerFunc(handler.Get)))
	if err := handler.RegisterDeleteRoute(mux, login.RequireAPIAuth, snapshotDeleteOrigin); err != nil {
		t.Fatal(err)
	}
	return &deleteApp{db: db, mux: mux, store: store, service: service}
}

func newDeleteDB(t *testing.T, migrations ...string) *sql.DB {
	t.Helper()
	databaseURL := os.Getenv("LEARNINGRECORD_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("統合テスト用のDB接続先が未指定です")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { admin.Close() })
	schema := pgx.Identifier{"prdelete_test_" + uuid.NewString()}.Sanitize()
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { db.Close() })
	for _, name := range migrations {
		body, err := os.ReadFile(filepath.Join("..", "..", "migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	return db
}

func insertDeleteUser(t *testing.T, db *sql.DB, githubID int, login string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO users (id, github_user_id, github_login) VALUES ($1, $2, $3)`, id, githubID, login); err != nil {
		t.Fatal(err)
	}
	return id
}

func insertDeleteSession(t *testing.T, db *sql.DB, userID string, expiresAt time.Time) *http.Cookie {
	t.Helper()
	secret, hash, err := auth.NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.NewStore(db).CreateSession(context.Background(), userID, hash, expiresAt); err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: "session", Value: secret}
}

func insertDeleteSnapshot(t *testing.T, db *sql.DB, store *deleteStore, userID, label string, prNumber int) (string, []string) {
	t.Helper()
	id := uuid.NewString()
	keys := []string{
		label + "/body.md",
		label + "/diff.patch",
		label + "/files.json",
		label + "/commits.json",
		label + "/review-comments.json",
		label + "/contents/0.txt",
		label + "/conversation.md",
	}
	changed, err := json.Marshal([]map[string]any{{
		"path": "main.go", "status": "modified", "content_stored": true, "content_key": keys[5],
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO pr_snapshots (
			id, user_id, html_url, owner, repo, pr_number, title, author_login, state, head_sha,
			body_key, diff_key, files_key, commits_key, review_comments_key, changed_files
		) VALUES ($1,$2,$3,'owner','repo',$4,'title','author','open','abc',$5,$6,$7,$8,$9,$10)
	`, id, userID, "https://github.com/owner/repo/pull/1", prNumber, keys[0], keys[1], keys[2], keys[3], keys[4], string(changed)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO conversation_uploads (id, user_id, pr_snapshot_id, filename, object_key)
		VALUES ($1, $2, $3, 'chat.md', $4)
	`, uuid.NewString(), userID, id, keys[6]); err != nil {
		t.Fatal(err)
	}
	if store != nil {
		store.mu.Lock()
		for _, key := range keys {
			store.objects[key] = struct{}{}
		}
		store.mu.Unlock()
	}
	return id, keys
}

func insertDeleteLearningRecord(t *testing.T, db *sql.DB, userID string, createdAt time.Time) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := db.Exec(`
		INSERT INTO learning_records (id, user_id, request_id, theme, questions, created_at)
		VALUES ($1, $2, $3, 'Go', '[]', $4)
	`, id, userID, uuid.NewString(), createdAt); err != nil {
		t.Fatal(err)
	}
	return id
}

func postSnapshotDelete(handler http.Handler, id, origin, bearer string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/pr-snapshots/"+id+"/delete", strings.NewReader(`{"ignored":true}`))
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	return res
}

func listedSnapshotIDs(t *testing.T, handler http.Handler, cookie *http.Cookie) map[string]bool {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/pr-snapshots", nil)
	req.AddCookie(cookie)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("list = %d %s", res.Code, res.Body)
	}
	var snapshots []struct {
		ID string `json:"ID"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &snapshots); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, snapshot := range snapshots {
		ids[snapshot.ID] = true
	}
	return ids
}

func checkDeleteNoContent(t *testing.T, res *httptest.ResponseRecorder) {
	t.Helper()
	if res.Code != http.StatusNoContent || res.Body.Len() != 0 || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("response: %d %v %q", res.Code, res.Header(), res.Body.String())
	}
}

func checkDeleteError(t *testing.T, res *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if res.Code != status || res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("response: %d %v %s", res.Code, res.Header(), res.Body.String())
	}
	var got map[string]string
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || got["error"] != code {
		t.Fatalf("error response: %s %v", res.Body.String(), err)
	}
}

func countDeleteRows(t *testing.T, db *sql.DB, table, column, id string) int {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT count(*) FROM "+table+" WHERE "+column+" = $1", id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func waitUntilDeleteBlocked(t *testing.T, ctx context.Context, db *sql.DB, blockerPID int, response <-chan *httptest.ResponseRecorder) (int, string) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var pid int
		var query string
		err := db.QueryRowContext(ctx, `
			SELECT pid, query FROM pg_stat_activity
			WHERE datname = current_database() AND $1 = ANY(pg_blocking_pids(pid))
		`, blockerPID).Scan(&pid, &query)
		if err == nil {
			return pid, query
		}
		if err != sql.ErrNoRows {
			t.Fatal(err)
		}
		select {
		case res := <-response:
			t.Fatalf("delete returned before waiting on PID %d: %d %s", blockerPID, res.Code, res.Body)
		case <-ctx.Done():
			t.Fatalf("waiting for delete to block on PID %d: %v", blockerPID, ctx.Err())
		case <-ticker.C:
		}
	}
}

func recvDelete(t *testing.T, ctx context.Context, response <-chan *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	select {
	case res := <-response:
		return res
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		return nil
	}
}
