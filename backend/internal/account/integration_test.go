package account

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kushima-takeshi/code-learning-companion/backend/internal/auth"
	"github.com/kushima-takeshi/code-learning-companion/backend/internal/config"
	"github.com/kushima-takeshi/code-learning-companion/backend/internal/connectiontoken"
	"github.com/kushima-takeshi/code-learning-companion/backend/internal/learningrecord"
)

const (
	accountDeletePath = "/web/account/delete"
	appOrigin         = "https://app.example"
	otherOrigin       = "https://other.example"
)

var accountMigrations = []string{
	"000002_auth.up.sql",
	"000003_pr_import.up.sql",
	"000004_learning_records.up.sql",
	"000005_connection_tokens.up.sql",
	"000006_connection_reconnections.up.sql",
	"000007_learning_record_repository.up.sql",
	"000008_learning_record_reviews.up.sql",
	"000009_review_notification_days.up.sql",
	"000010_review_notification_emails.up.sql",
	"000011_review_notification_unsubscribe.up.sql",
	"000012_learning_record_review_ended.up.sql",
	"000013_connection_reconnections_cascade.up.sql",
}

type fakeStore struct {
	mu      sync.Mutex
	deleted []string
	fail    error
}

func (s *fakeStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleted = append(s.deleted, key)
	return s.fail
}

func (s *fakeStore) keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.deleted...)
}

type testApp struct {
	db      *sql.DB
	mux     http.Handler
	tokens  *connectiontoken.Service
	store   *fakeStore
	service *Service
	login   *auth.Handler
}

func TestConnectionReconnectionCascadeMigration(t *testing.T) {
	db := newAccountDB(t, accountMigrations[:len(accountMigrations)-1]...)
	assertReconnectionDeleteRule(t, db, "a")

	applyMigration(t, db, "000013_connection_reconnections_cascade.up.sql")
	assertReconnectionDeleteRule(t, db, "c")

	applyMigration(t, db, "000013_connection_reconnections_cascade.down.sql")
	assertReconnectionDeleteRule(t, db, "a")

	applyMigration(t, db, "000013_connection_reconnections_cascade.up.sql")
	assertReconnectionDeleteRule(t, db, "c")
}

func TestAccountDeleteHTTPIntegration(t *testing.T) {
	app := newTestApp(t, true)
	now := time.Now().UTC()
	owner := insertUser(t, app.db, 11, "owner")
	other := insertUser(t, app.db, 22, "other")
	cookie := insertSession(t, app.db, owner, now.Add(time.Hour))
	otherCookie := insertSession(t, app.db, other, now.Add(time.Hour))
	secondCookie := insertSession(t, app.db, owner, now.Add(time.Hour))

	ownerToken, err := app.tokens.Issue(t.Context(), owner, "owner-mcp")
	if err != nil {
		t.Fatal(err)
	}
	newToken, err := app.tokens.Issue(t.Context(), owner, "owner-new")
	if err != nil {
		t.Fatal(err)
	}
	otherToken, err := app.tokens.Issue(t.Context(), other, "other-mcp")
	if err != nil {
		t.Fatal(err)
	}
	insertReconnection(t, app.db, owner, ownerToken.Token.ID, newToken.Token.ID, now)

	ownerRecord := insertLearningRecord(t, app.db, owner, now.Add(-96*time.Hour))
	otherRecord := insertLearningRecord(t, app.db, other, now.Add(-96*time.Hour))
	insertReview(t, app.db, ownerRecord, owner, now)
	insertReview(t, app.db, otherRecord, other, now)
	insertNotificationDay(t, app.db, owner, now)
	insertNotificationDay(t, app.db, other, now)
	pendingToken := insertPendingEmail(t, app.db, owner, now)
	insertVerifiedEmail(t, app.db, other, now)

	ownerKeys := insertSnapshot(t, app.db, owner, "owner")
	otherKeys := insertSnapshot(t, app.db, other, "other")

	t.Run("no_session", func(t *testing.T) {
		checkError(t, postDelete(app.mux, appOrigin, "", nil), http.StatusUnauthorized, "unauthorized")
	})
	t.Run("bearer_without_session", func(t *testing.T) {
		checkError(t, postDelete(app.mux, appOrigin, ownerToken.Secret, nil), http.StatusUnauthorized, "unauthorized")
	})
	t.Run("bearer_path_is_unregistered", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/account/delete", nil)
		req.Header.Set("Authorization", "Bearer "+ownerToken.Secret)
		res := httptest.NewRecorder()
		app.mux.ServeHTTP(res, req)
		if res.Code != http.StatusNotFound {
			t.Fatalf("bearer delete path = %d %s", res.Code, res.Body)
		}
	})
	t.Run("cross_origin", func(t *testing.T) {
		checkError(t, postDelete(app.mux, otherOrigin, "", cookie), http.StatusForbidden, "cross_origin_forbidden")
		if countRows(t, app.db, "users", "id", owner) != 1 {
			t.Fatal("cross-origin delete must keep the user")
		}
	})

	res := postDelete(app.mux, appOrigin, "", cookie)
	checkNoContent(t, res)
	assertSessionCleared(t, res)

	for _, table := range []string{
		"users", "sessions", "learning_records", "learning_record_reviews",
		"connection_tokens", "connection_reconnections", "review_notification_days",
		"review_notification_emails", "pr_snapshots", "conversation_uploads",
	} {
		column := "user_id"
		id := owner
		if table == "users" {
			column = "id"
		}
		if table == "learning_record_reviews" {
			if countRows(t, app.db, table, "learning_record_id", ownerRecord) != 0 {
				t.Fatalf("%s still has the deleted owner's rows", table)
			}
			if countRows(t, app.db, table, "learning_record_id", otherRecord) != 1 {
				t.Fatalf("%s lost the other user's rows", table)
			}
			continue
		}
		if countRows(t, app.db, table, column, id) != 0 {
			t.Fatalf("%s still has the deleted owner's rows", table)
		}
	}
	if countRows(t, app.db, "users", "id", other) != 1 ||
		countRows(t, app.db, "learning_records", "id", otherRecord) != 1 ||
		countRows(t, app.db, "connection_tokens", "user_id", other) != 1 ||
		countRows(t, app.db, "pr_snapshots", "user_id", other) != 1 {
		t.Fatal("other user's rows must remain")
	}
	if got := listRequest(app.mux, http.MethodGet, "/web/learning-records", "", otherCookie); got.Code != http.StatusOK {
		t.Fatalf("other session after delete = %d %s", got.Code, got.Body)
	}

	deleted := map[string]bool{}
	for _, key := range app.store.keys() {
		deleted[key] = true
	}
	for _, key := range ownerKeys {
		if !deleted[key] {
			t.Fatalf("missing deleted object %q in %v", key, app.store.keys())
		}
	}
	for _, key := range otherKeys {
		if deleted[key] {
			t.Fatalf("deleted the other user's object %q", key)
		}
	}

	t.Run("mcp_token_after_delete", func(t *testing.T) {
		save := httptest.NewRequest(http.MethodPost, "/learning-records", strings.NewReader(`{"request_id":"`+uuid.NewString()+`","theme":"Go","questions":[]}`))
		save.Header.Set("Authorization", "Bearer "+ownerToken.Secret)
		save.Header.Set("Content-Type", "application/json")
		saveRes := httptest.NewRecorder()
		app.mux.ServeHTTP(saveRes, save)
		checkError(t, saveRes, http.StatusUnauthorized, "unauthorized")

		get := listRequest(app.mux, http.MethodGet, "/learning-records/"+ownerRecord, ownerToken.Secret, nil)
		checkError(t, get, http.StatusUnauthorized, "unauthorized")
		if otherGet := listRequest(app.mux, http.MethodGet, "/learning-records", otherToken.Secret, nil); otherGet.Code != http.StatusOK {
			t.Fatalf("other token after delete = %d %s", otherGet.Code, otherGet.Body)
		}
	})
	t.Run("other_device_session_after_delete", func(t *testing.T) {
		checkError(t, listRequest(app.mux, http.MethodGet, "/web/learning-records", "", secondCookie), http.StatusUnauthorized, "unauthorized")
		me := listRequest(app.mux, http.MethodGet, "/auth/me", "", cookie)
		if me.Code != http.StatusUnauthorized {
			t.Fatalf("deleted session /auth/me = %d %s", me.Code, me.Body)
		}
	})
	t.Run("confirm_link_after_delete", func(t *testing.T) {
		confirm := listRequest(app.mux, http.MethodGet, "/web/notification-email/confirm?token="+pendingToken, "", nil)
		if confirm.Code != http.StatusFound || confirm.Header().Get("Location") != appOrigin+"/?notification_email=invalid" {
			t.Fatalf("confirm after delete = %d %s", confirm.Code, confirm.Header().Get("Location"))
		}
	})
	t.Run("same_github_login_creates_new_user", func(t *testing.T) {
		newID, err := auth.NewStore(app.db).UpsertUser(t.Context(), 11, "owner", sql.NullString{}, sql.NullString{})
		if err != nil {
			t.Fatal(err)
		}
		if newID == owner {
			t.Fatal("re-login reused the deleted user id")
		}
		if countRows(t, app.db, "learning_records", "user_id", newID) != 0 ||
			countRows(t, app.db, "pr_snapshots", "user_id", newID) != 0 {
			t.Fatal("re-login must start with empty data")
		}
	})
}

func TestAccountDeleteStorageFailureKeepsDBDelete(t *testing.T) {
	app := newTestApp(t, true)
	app.store.fail = errors.New("s3 unavailable")
	owner := insertUser(t, app.db, 31, "owner")
	cookie := insertSession(t, app.db, owner, time.Now().Add(time.Hour))
	keys := insertSnapshot(t, app.db, owner, "fail")

	var logs bytes.Buffer
	app.service.logf = log.New(&logs, "", 0).Printf
	res := postDelete(app.mux, appOrigin, "", cookie)
	checkNoContent(t, res)
	if countRows(t, app.db, "users", "id", owner) != 0 {
		t.Fatal("storage failure must keep the committed DB delete")
	}
	if len(app.store.keys()) != len(keys) {
		t.Fatalf("attempted deletes = %v, want %v", app.store.keys(), keys)
	}
	if !strings.Contains(logs.String(), "failed to delete object") {
		t.Fatalf("storage failure was not logged: %q", logs.String())
	}
}

func TestAccountDeleteWithoutStorageLogsAndSucceeds(t *testing.T) {
	app := newTestApp(t, false)
	owner := insertUser(t, app.db, 32, "owner")
	cookie := insertSession(t, app.db, owner, time.Now().Add(time.Hour))
	insertSnapshot(t, app.db, owner, "nostore")

	var logs bytes.Buffer
	app.service.logf = log.New(&logs, "", 0).Printf
	checkNoContent(t, postDelete(app.mux, appOrigin, "", cookie))
	if countRows(t, app.db, "users", "id", owner) != 0 {
		t.Fatal("missing storage must still delete the user")
	}
	if !strings.Contains(logs.String(), "storage is not configured") {
		t.Fatalf("missing storage was not logged: %q", logs.String())
	}
}

func TestAccountDeleteMissingUserIsUnauthorized(t *testing.T) {
	app := newTestApp(t, true)
	owner := insertUser(t, app.db, 41, "owner")
	cookie := insertSession(t, app.db, owner, time.Now().Add(time.Hour))
	if _, err := app.db.Exec(`DELETE FROM users WHERE id = $1`, owner); err != nil {
		t.Fatal(err)
	}
	// The session row is gone with the user, so the middleware returns 401.
	checkError(t, postDelete(app.mux, appOrigin, "", cookie), http.StatusUnauthorized, "unauthorized")

	if err := app.service.DeleteAccount(t.Context(), owner); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("missing user delete = %v", err)
	}
}

func TestAccountDeleteDatabaseFailure(t *testing.T) {
	app := newTestApp(t, true)
	owner := insertUser(t, app.db, 51, "owner")
	cookie := insertSession(t, app.db, owner, time.Now().Add(time.Hour))
	if _, err := app.db.Exec(`DROP TABLE pr_snapshots CASCADE`); err != nil {
		t.Fatal(err)
	}
	checkError(t, postDelete(app.mux, appOrigin, "", cookie), http.StatusInternalServerError, "internal_error")
	if countRows(t, app.db, "users", "id", owner) != 1 {
		t.Fatal("failed delete must keep the user")
	}
}

func TestAccountDeleteDoesNotSendReviewNotification(t *testing.T) {
	app := newTestApp(t, true)
	morning := time.Date(2026, 12, 20, 23, 0, 0, 0, time.UTC) // 08:00 JST on 2026-12-21
	owner := insertUser(t, app.db, 61, "owner")
	cookie := insertSession(t, app.db, owner, time.Now().Add(time.Hour))
	insertVerifiedEmail(t, app.db, owner, morning)
	insertLearningRecord(t, app.db, owner, morning.Add(-96*time.Hour))

	sender := &mailRecorder{}
	records := learningrecord.New(app.db)
	delivery := learningrecord.ReviewNotificationDelivery{Sender: sender, AppURL: appOrigin}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tx, err := app.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			t.Errorf("rollback: %v", err)
		}
	}()
	var blockerPID int
	if err := tx.QueryRowContext(ctx, "SELECT pg_backend_pid() FROM users WHERE id = $1 FOR UPDATE", owner).Scan(&blockerPID); err != nil {
		t.Fatal(err)
	}

	deleteDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		deleteDone <- postDelete(app.mux, appOrigin, "", cookie)
	}()
	waitUntilBlocked(t, ctx, app.db, blockerPID, deleteDone)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	notifyDone := make(chan error, 1)
	go func() {
		notifyDone <- records.SendDueReviewNotifications(ctx, morning, delivery)
	}()
	select {
	case res := <-deleteDone:
		checkNoContent(t, res)
	case <-ctx.Done():
		t.Fatal("delete did not finish")
	}
	select {
	case err := <-notifyDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("notification did not finish")
	}
	if sender.count() != 0 {
		t.Fatalf("notification sent after account delete: %d", sender.count())
	}
	if countRows(t, app.db, "users", "id", owner) != 0 {
		t.Fatal("user remained after serialized delete")
	}
}

func TestAccountDeleteWaitsForReviewNotification(t *testing.T) {
	app := newTestApp(t, true)
	morning := time.Date(2026, 12, 20, 23, 0, 0, 0, time.UTC) // 08:00 JST on 2026-12-21
	owner := insertUser(t, app.db, 62, "owner")
	cookie := insertSession(t, app.db, owner, time.Now().Add(time.Hour))
	insertVerifiedEmail(t, app.db, owner, morning)
	insertLearningRecord(t, app.db, owner, morning.Add(-96*time.Hour))

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	sender := &mailRecorder{block: func() {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
		}
	}}
	records := learningrecord.New(app.db)
	delivery := learningrecord.ReviewNotificationDelivery{Sender: sender, AppURL: appOrigin}

	notifyDone := make(chan error, 1)
	go func() {
		notifyDone <- records.SendDueReviewNotifications(ctx, morning, delivery)
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("notification send did not start")
	}

	deleteDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		deleteDone <- postDelete(app.mux, appOrigin, "", cookie)
	}()
	waitUntilUserLockWait(t, ctx, app.db, deleteDone)
	if countRows(t, app.db, "users", "id", owner) != 1 {
		t.Fatal("delete must wait while notification holds the user lock")
	}

	close(release)
	select {
	case err := <-notifyDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("notification did not finish")
	}
	if sender.count() != 1 {
		t.Fatalf("notification sent while holding the user lock: %d", sender.count())
	}
	select {
	case res := <-deleteDone:
		checkNoContent(t, res)
	case <-ctx.Done():
		t.Fatal("delete did not finish after notification")
	}
	if countRows(t, app.db, "users", "id", owner) != 0 {
		t.Fatal("user remained after delete waited for notification")
	}
}

type mailRecorder struct {
	mu    sync.Mutex
	mails int
	block func()
}

func (r *mailRecorder) Send(context.Context, learningrecord.ReviewMail) error {
	if r.block != nil {
		r.block()
	}
	r.mu.Lock()
	r.mails++
	r.mu.Unlock()
	return nil
}

func (r *mailRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.mails
}

func newTestApp(t *testing.T, withStore bool) *testApp {
	t.Helper()
	db := newAccountDB(t, accountMigrations...)
	store := &fakeStore{}
	var objects ObjectStore
	if withStore {
		objects = store
	}
	service := New(db, objects)
	tokens := connectiontoken.New(db)
	login := auth.NewHandler(config.Config{CORSOrigin: appOrigin}, auth.NewStore(db))
	mux := http.NewServeMux()
	records := learningrecord.NewHandler(learningrecord.New(db))
	records.RegisterRoutes(mux, tokens)
	if err := records.RegisterWebRoutes(mux, login.RequireAPIAuth, appOrigin, learningrecord.NotificationEmailDelivery{}); err != nil {
		t.Fatal(err)
	}
	if err := NewHandler(service).RegisterRoutes(mux, login.RequireAPIAuth, appOrigin); err != nil {
		t.Fatal(err)
	}
	mux.Handle("GET /auth/me", login.RequireAuth(http.HandlerFunc(login.Me)))
	return &testApp{db: db, mux: mux, tokens: tokens, store: store, service: service, login: login}
}

func newAccountDB(t *testing.T, migrations ...string) *sql.DB {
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
	t.Cleanup(func() {
		if err := admin.Close(); err != nil {
			t.Errorf("close admin db: %v", err)
		}
	})
	schema := pgx.Identifier{"account_test_" + uuid.NewString()}.Sanitize()
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("テスト用スキーマの削除に失敗: %v", err)
		}
	})
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close db: %v", err)
		}
	})
	for _, name := range migrations {
		applyMigration(t, db, name)
	}
	return db
}

func applyMigration(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "migrations", name))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(body)); err != nil {
		t.Fatalf("%sの適用に失敗: %v", name, err)
	}
}

func assertReconnectionDeleteRule(t *testing.T, db *sql.DB, want string) {
	t.Helper()
	rows, err := db.Query(`
		SELECT c.conname, c.confdeltype
		FROM pg_constraint c
		JOIN pg_class t ON t.oid = c.conrelid
		JOIN pg_namespace n ON n.oid = t.relnamespace
		WHERE n.nspname = current_schema()
		  AND c.conname IN (
			'connection_reconnections_user_id_old_token_id_fkey',
			'connection_reconnections_user_id_new_token_id_fkey'
		)
		ORDER BY c.conname
	`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close rows: %v", err)
		}
	}()
	got := map[string]string{}
	for rows.Next() {
		var name, rule string
		if err := rows.Scan(&name, &rule); err != nil {
			t.Fatal(err)
		}
		got[name] = rule
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"connection_reconnections_user_id_old_token_id_fkey",
		"connection_reconnections_user_id_new_token_id_fkey",
	} {
		if got[name] != want {
			t.Fatalf("%s delete rule = %q, want %q", name, got[name], want)
		}
	}
}

func insertUser(t *testing.T, db *sql.DB, githubID int, login string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO users (id, github_user_id, github_login) VALUES ($1, $2, $3)`, id, githubID, login); err != nil {
		t.Fatal(err)
	}
	return id
}

func insertSession(t *testing.T, db *sql.DB, userID string, expiresAt time.Time) *http.Cookie {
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

func insertLearningRecord(t *testing.T, db *sql.DB, userID string, createdAt time.Time) string {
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

func insertReview(t *testing.T, db *sql.DB, recordID, userID string, savedAt time.Time) {
	t.Helper()
	if _, err := db.Exec(`
		INSERT INTO learning_record_reviews (learning_record_id, user_id, stage, result, saved_at)
		VALUES ($1, $2, 1, 'できた', $3)
	`, recordID, userID, savedAt); err != nil {
		t.Fatal(err)
	}
}

func insertNotificationDay(t *testing.T, db *sql.DB, userID string, at time.Time) {
	t.Helper()
	if _, err := db.Exec(`
		INSERT INTO review_notification_days (user_id, notified_on, due_count, logged_at)
		VALUES ($1, $2::date, 1, $3)
	`, userID, at.Format(time.DateOnly), at); err != nil {
		t.Fatal(err)
	}
}

func insertVerifiedEmail(t *testing.T, db *sql.DB, userID string, at time.Time) {
	t.Helper()
	if _, err := db.Exec(`
		INSERT INTO review_notification_emails (user_id, verified_email, verified_at, consented_at, updated_at)
		VALUES ($1, $2, $3, $3, $3)
	`, userID, userID+"@example.test", at); err != nil {
		t.Fatal(err)
	}
}

func insertPendingEmail(t *testing.T, db *sql.DB, userID string, at time.Time) string {
	t.Helper()
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO review_notification_emails (
			user_id, pending_email, pending_token_hash, pending_expires_at, pending_consented_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $5)
	`, userID, "pending@example.test", hash, at.Add(24*time.Hour), at); err != nil {
		t.Fatal(err)
	}
	return token
}

func insertReconnection(t *testing.T, db *sql.DB, userID, oldID, newID string, createdAt time.Time) {
	t.Helper()
	if _, err := db.Exec(`
		INSERT INTO connection_reconnections (
			user_id, old_token_id, new_token_id, state, created_at, expires_at
		) VALUES ($1, $2, $3, 'pending', $4, $5)
	`, userID, oldID, newID, createdAt, createdAt.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func insertSnapshot(t *testing.T, db *sql.DB, userID, label string) []string {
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
		) VALUES ($1,$2,$3,'owner','repo',1,'title','author','open','abc',$4,$5,$6,$7,$8,$9)
	`, id, userID, "https://github.com/owner/repo/pull/1", keys[0], keys[1], keys[2], keys[3], keys[4], string(changed)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO conversation_uploads (id, user_id, pr_snapshot_id, filename, object_key)
		VALUES ($1, $2, $3, 'chat.md', $4)
	`, uuid.NewString(), userID, id, keys[6]); err != nil {
		t.Fatal(err)
	}
	return keys
}

func postDelete(handler http.Handler, origin, bearer string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, accountDeletePath, strings.NewReader(`{"ignored":true}`))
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

func listRequest(handler http.Handler, method, path, secret string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	return res
}

func checkNoContent(t *testing.T, res *httptest.ResponseRecorder) {
	t.Helper()
	if res.Code != http.StatusNoContent || res.Body.Len() != 0 || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("response: %d %v %q", res.Code, res.Header(), res.Body.String())
	}
}

func checkError(t *testing.T, res *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if res.Code != status || res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("response: %d %v %s", res.Code, res.Header(), res.Body.String())
	}
	var got map[string]string
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || got["error"] != code {
		t.Fatalf("error response: %s %v", res.Body.String(), err)
	}
}

func assertSessionCleared(t *testing.T, res *httptest.ResponseRecorder) {
	t.Helper()
	for _, cookie := range res.Result().Cookies() {
		if cookie.Name == "session" && cookie.Value == "" && cookie.MaxAge < 0 && cookie.Path == "/" && cookie.HttpOnly {
			return
		}
	}
	t.Fatalf("session cookie was not cleared: %v", res.Header().Values("Set-Cookie"))
}

func countRows(t *testing.T, db *sql.DB, table, column, id string) int {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT count(*) FROM "+table+" WHERE "+column+" = $1", id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func waitUntilUserLockWait(t *testing.T, ctx context.Context, db *sql.DB, response <-chan *httptest.ResponseRecorder) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting bool
		err := db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM pg_stat_activity
				WHERE datname = current_database()
				  AND wait_event_type = 'Lock'
				  AND query LIKE 'SELECT id FROM users WHERE id = $1 FOR UPDATE%'
			)
		`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		select {
		case res := <-response:
			t.Fatalf("delete returned before waiting on the user lock: %d %s", res.Code, res.Body)
		case <-ctx.Done():
			t.Fatalf("waiting for delete to block on the user lock: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}

func waitUntilBlocked(t *testing.T, ctx context.Context, db *sql.DB, blockerPID int, response <-chan *httptest.ResponseRecorder) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var pid int
		err := db.QueryRowContext(ctx, `
			SELECT pid FROM pg_stat_activity
			WHERE datname = current_database() AND $1 = ANY(pg_blocking_pids(pid))
		`, blockerPID).Scan(&pid)
		if err == nil {
			return
		}
		if err != sql.ErrNoRows {
			t.Fatal(err)
		}
		select {
		case res := <-response:
			t.Fatalf("delete returned before waiting: %d %s", res.Code, res.Body)
		case <-ctx.Done():
			t.Fatalf("waiting for delete to block on PID %d: %v", blockerPID, ctx.Err())
		case <-ticker.C:
		}
	}
}

func TestAccountDeleteRouteRejectsInvalidTrustedOrigin(t *testing.T) {
	mux := http.NewServeMux()
	login := auth.NewHandler(config.Config{}, nil)
	if err := NewHandler(New(nil, nil)).RegisterRoutes(mux, login.RequireAPIAuth, "https://app.example/path"); err == nil {
		t.Fatal("trusted origin must not contain a path")
	}
}
