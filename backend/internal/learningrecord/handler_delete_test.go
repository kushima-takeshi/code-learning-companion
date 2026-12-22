package learningrecord

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func postDelete(handler http.Handler, id, origin, bearer string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, webLearningRecordsPath+"/"+id+"/delete", nil)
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

func checkNoContent(t *testing.T, res *httptest.ResponseRecorder) {
	t.Helper()
	if res.Code != http.StatusNoContent || res.Body.Len() != 0 ||
		res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("Content-Type") != "" {
		t.Fatalf("response: %d %v %q", res.Code, res.Header(), res.Body.String())
	}
}

func countLearningRows(t *testing.T, db *sql.DB, table, id string) int {
	t.Helper()
	var count int
	err := db.QueryRow("SELECT count(*) FROM "+table+" WHERE "+rowIDColumn(table)+" = $1", id).Scan(&count)
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func rowIDColumn(table string) string {
	if table == "learning_record_reviews" {
		return "learning_record_id"
	}
	return "id"
}

func listedRecordIDs(t *testing.T, handler http.Handler, path, secret string, cookie *http.Cookie) map[string]bool {
	t.Helper()
	res := listRequest(handler, http.MethodGet, path, secret, cookie)
	page := decodeWebRecordJSON[struct {
		Records []struct {
			ID string `json:"id"`
		} `json:"records"`
	}](t, res)
	ids := map[string]bool{}
	for _, record := range page.Records {
		ids[record.ID] = true
	}
	return ids
}

func TestDeleteLearningRecordHTTPIntegration(t *testing.T) {
	db, handler, tokens := newListHTTP(t, reviewMigration, reviewNotificationMigration, notificationEmailMigration, notificationUnsubscribeMigration)
	now := time.Now().UTC()
	owner, other := listUser(t, db, 1), listUser(t, db, 2)
	cookie := learningSession(t, db, owner, now.Add(time.Hour))
	otherCookie := learningSession(t, db, other, now.Add(time.Hour))
	token, err := tokens.Issue(t.Context(), owner, "owner")
	if err != nil {
		t.Fatal(err)
	}
	deletedID, keptID, otherID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	createdAt := now.Add(-400 * time.Hour)
	insertReviewRecord(t, db, deletedID, owner, createdAt)
	insertReviewRecord(t, db, keptID, owner, now)
	insertReviewRecord(t, db, otherID, other, createdAt)
	for _, row := range []struct{ id, userID string }{{deletedID, owner}, {otherID, other}} {
		if _, err := db.Exec(`
			INSERT INTO learning_record_reviews (learning_record_id, user_id, stage, result, saved_at)
			VALUES ($1, $2, 1, 'できた', $3)
		`, row.id, row.userID, now); err != nil {
			t.Fatal(err)
		}
	}
	verifiedNotificationEmail(t, db, owner, oldNotificationEmail, now, nil)

	// The deleted record has no PR id. Stage 1 is saved, so stage 2 is already due.
	if !listedRecordIDs(t, handler, webLearningRecordsPath, "", cookie)[deletedID] ||
		!listedRecordIDs(t, handler, dueReviewsPath, "", cookie)[deletedID] ||
		!listedRecordIDs(t, handler, "/learning-records", token.Secret, nil)[deletedID] {
		t.Fatal("record must be visible before delete")
	}
	candidates, err := New(db).listDueReviewNotifications(t.Context(), now, now.Format(time.DateOnly))
	if err != nil || len(candidates) != 1 || candidates[0].userID != owner || candidates[0].dueCount != 1 {
		t.Fatalf("notification candidates before delete = %+v, err = %v", candidates, err)
	}

	t.Run("no_session", func(t *testing.T) {
		checkListError(t, postDelete(handler, deletedID, reviewEndOrigin, "", nil), http.StatusUnauthorized, "unauthorized")
	})
	t.Run("bearer_without_session", func(t *testing.T) {
		checkListError(t, postDelete(handler, deletedID, reviewEndOrigin, token.Secret, nil), http.StatusUnauthorized, "unauthorized")
	})
	t.Run("bearer_path_is_unregistered", func(t *testing.T) {
		res := listRequest(handler, http.MethodPost, "/learning-records/"+deletedID+"/delete", token.Secret, nil)
		if res.Code != http.StatusNotFound || strings.Contains(res.Body.String(), "record_not_found") {
			t.Fatalf("bearer delete path = %d %s", res.Code, res.Body)
		}
	})
	t.Run("cross_origin", func(t *testing.T) {
		checkListError(t, postDelete(handler, deletedID, "https://other.example", "", cookie), http.StatusForbidden, "cross_origin_forbidden")
	})
	t.Run("invalid_id", func(t *testing.T) {
		checkListError(t, postDelete(handler, "bad-id", reviewEndOrigin, "", cookie), http.StatusBadRequest, "invalid_record_id")
	})
	t.Run("other_owner", func(t *testing.T) {
		checkListError(t, postDelete(handler, otherID, reviewEndOrigin, "", cookie), http.StatusNotFound, "record_not_found")
	})
	t.Run("missing_record", func(t *testing.T) {
		checkListError(t, postDelete(handler, uuid.NewString(), reviewEndOrigin, "", cookie), http.StatusNotFound, "record_not_found")
	})
	if countLearningRows(t, db, "learning_records", deletedID) != 1 ||
		countLearningRows(t, db, "learning_record_reviews", deletedID) != 1 ||
		countLearningRows(t, db, "learning_records", otherID) != 1 ||
		countLearningRows(t, db, "learning_record_reviews", otherID) != 1 {
		t.Fatal("rejected deletes changed stored rows")
	}

	t.Run("delete_own_record", func(t *testing.T) {
		checkNoContent(t, postDelete(handler, deletedID, reviewEndOrigin, "", cookie))
	})
	if countLearningRows(t, db, "learning_records", deletedID) != 0 ||
		countLearningRows(t, db, "learning_record_reviews", deletedID) != 0 {
		t.Fatal("delete must remove the record and its reviews")
	}
	if countLearningRows(t, db, "learning_records", otherID) != 1 ||
		countLearningRows(t, db, "learning_record_reviews", otherID) != 1 ||
		countLearningRows(t, db, "learning_records", keptID) != 1 {
		t.Fatal("delete removed another record")
	}

	t.Run("web_detail_missing", func(t *testing.T) {
		checkListError(t, listRequest(handler, http.MethodGet, webLearningRecordsPath+"/"+deletedID, "", cookie), http.StatusNotFound, "record_not_found")
	})
	t.Run("web_list_omits_deleted", func(t *testing.T) {
		ids := listedRecordIDs(t, handler, webLearningRecordsPath, "", cookie)
		if ids[deletedID] || !ids[keptID] || ids[otherID] {
			t.Fatalf("web list = %v", ids)
		}
	})
	t.Run("due_list_omits_deleted", func(t *testing.T) {
		ids := listedRecordIDs(t, handler, dueReviewsPath, "", cookie)
		if ids[deletedID] || ids[keptID] {
			t.Fatalf("due list = %v", ids)
		}
	})
	t.Run("notification_candidates_omit_deleted", func(t *testing.T) {
		candidates, err := New(db).listDueReviewNotifications(t.Context(), now, now.Format(time.DateOnly))
		if err != nil || len(candidates) != 0 {
			t.Fatalf("notification candidates = %+v, err = %v", candidates, err)
		}
	})
	t.Run("bearer_detail_missing", func(t *testing.T) {
		checkListError(t, listRequest(handler, http.MethodGet, "/learning-records/"+deletedID, token.Secret, nil), http.StatusNotFound, "record_not_found")
	})
	t.Run("bearer_list_omits_deleted", func(t *testing.T) {
		ids := listedRecordIDs(t, handler, "/learning-records", token.Secret, nil)
		if ids[deletedID] || !ids[keptID] {
			t.Fatalf("bearer list = %v", ids)
		}
	})
	t.Run("review_save_missing", func(t *testing.T) {
		checkListError(t, postReview(t.Context(), handler, deletedID, `{"result":"できた","stage":2}`, reviewEndOrigin, cookie), http.StatusNotFound, "record_not_found")
	})
	t.Run("review_end_missing", func(t *testing.T) {
		checkListError(t, postReviewEnd(handler, deletedID, `{"ended":true}`, reviewEndOrigin, cookie), http.StatusNotFound, "record_not_found")
	})
	t.Run("review_resume_missing", func(t *testing.T) {
		checkListError(t, postReviewEnd(handler, deletedID, `{"ended":false}`, reviewEndOrigin, cookie), http.StatusNotFound, "record_not_found")
	})
	t.Run("delete_twice", func(t *testing.T) {
		checkListError(t, postDelete(handler, deletedID, reviewEndOrigin, "", cookie), http.StatusNotFound, "record_not_found")
	})
	t.Run("other_record_remains", func(t *testing.T) {
		res := listRequest(handler, http.MethodGet, webLearningRecordsPath+"/"+otherID, "", otherCookie)
		if res.Code != http.StatusOK {
			t.Fatalf("other detail = %d %s", res.Code, res.Body)
		}
	})
}

func TestDeleteLearningRecordDatabaseError(t *testing.T) {
	db, handler, _ := newListHTTP(t, reviewMigration)
	now := time.Now()
	owner := listUser(t, db, 1)
	cookie := learningSession(t, db, owner, now.Add(time.Hour))
	id := uuid.NewString()
	insertReviewRecord(t, db, id, owner, now)
	if _, err := db.Exec("ALTER TABLE learning_records RENAME TO test_learning_records"); err != nil {
		t.Fatal(err)
	}
	checkListError(t, postDelete(handler, id, reviewEndOrigin, "", cookie), http.StatusInternalServerError, "internal_error")
	var count int
	if err := db.QueryRow("SELECT count(*) FROM test_learning_records WHERE id = $1", id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("renamed rows = %d, err = %v", count, err)
	}
}

func TestDeleteSerializesWithReviewSaveAndEnd(t *testing.T) {
	db, handler, _ := newListHTTP(t, reviewMigration)
	owner := listUser(t, db, 1)
	now := time.Now()
	cookie := learningSession(t, db, owner, now.Add(time.Hour))
	for _, tc := range []struct {
		name       string
		reviewBody string
	}{
		{"save", `{"result":"できた","stage":2}`},
		{"end", `{"ended":true}`},
		{"resume", `{"ended":false}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := uuid.NewString()
			insertReviewRecord(t, db, id, owner, now.Add(-400*time.Hour))
			if res := postReview(t.Context(), handler, id, `{"result":"できた","stage":1}`, reviewEndOrigin, cookie); res.Code != http.StatusCreated {
				t.Fatalf("seed review: %d %s", res.Code, res.Body)
			}
			if tc.name == "resume" {
				if res := postReviewEnd(handler, id, `{"ended":true}`, reviewEndOrigin, cookie); res.Code != http.StatusOK {
					t.Fatalf("seed review end: %d %s", res.Code, res.Body)
				}
			}

			var requests sync.WaitGroup
			defer requests.Wait()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			requestHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				handler.ServeHTTP(w, r.WithContext(ctx))
			})
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
					t.Errorf("rollback: %v", err)
				}
			}()
			var blockerPID int
			if err := tx.QueryRowContext(ctx, `
				SELECT pg_backend_pid() FROM learning_records
				WHERE id = $1 AND user_id = $2
				FOR UPDATE
			`, id, owner).Scan(&blockerPID); err != nil {
				t.Fatal(err)
			}

			deleteResponse := make(chan *httptest.ResponseRecorder, 1)
			requests.Go(func() {
				deleteResponse <- postDelete(requestHandler, id, reviewEndOrigin, "", cookie)
			})
			deletePID, query := waitUntilHTTPBlocked(t, ctx, db, blockerPID, "delete", deleteResponse)
			query = strings.ToUpper(strings.TrimSpace(query))
			if !strings.HasPrefix(query, "SELECT ") || !strings.Contains(query, "FOR UPDATE") {
				t.Fatalf("delete must wait on SELECT FOR UPDATE before deleting, got %q", query)
			}

			reviewResponse := make(chan *httptest.ResponseRecorder, 1)
			requests.Go(func() {
				if tc.name == "save" {
					reviewResponse <- postReview(ctx, requestHandler, id, tc.reviewBody, reviewEndOrigin, cookie)
					return
				}
				reviewResponse <- postReviewEnd(requestHandler, id, tc.reviewBody, reviewEndOrigin, cookie)
			})
			// The review must wait behind the delete before we release the initial lock.
			waitUntilHTTPBlocked(t, ctx, db, deletePID, tc.name, reviewResponse)
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			select {
			case res := <-deleteResponse:
				checkNoContent(t, res)
			case <-ctx.Done():
				t.Fatalf("waiting for delete response: %v", ctx.Err())
			}
			select {
			case res := <-reviewResponse:
				checkListError(t, res, http.StatusNotFound, "record_not_found")
			case <-ctx.Done():
				t.Fatalf("waiting for %s response: %v", tc.name, ctx.Err())
			}
			if countLearningRows(t, db, "learning_records", id) != 0 ||
				countLearningRows(t, db, "learning_record_reviews", id) != 0 {
				t.Fatal("row remained after the serialized delete")
			}
		})
	}
}

func waitUntilHTTPBlocked(t *testing.T, ctx context.Context, db *sql.DB, blockerPID int, operation string, response <-chan *httptest.ResponseRecorder) (int, string) {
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
			t.Fatalf("checking whether %s is blocked by PID %d: %v", operation, blockerPID, err)
		}
		select {
		case res := <-response:
			t.Fatalf("%s returned before waiting on PID %d: %d %s", operation, blockerPID, res.Code, res.Body)
		case <-ctx.Done():
			t.Fatalf("waiting for %s to block on PID %d: %v", operation, blockerPID, ctx.Err())
		case <-ticker.C:
		}
	}
}

func TestDeleteLearningRecordWaitsForRowLock(t *testing.T) {
	db := newIntegrationDB(t, reviewMigration)
	owner := listUser(t, db, 1)
	id := uuid.NewString()
	insertReviewRecord(t, db, id, owner, time.Now())
	service := New(db)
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
	var blockerPID int
	if err := tx.QueryRowContext(ctx, "SELECT pg_backend_pid() FROM learning_records WHERE id = $1 FOR UPDATE", id).Scan(&blockerPID); err != nil {
		t.Fatal(err)
	}

	result := make(chan error, 1)
	go func() {
		result <- service.deleteLearningRecord(ctx, owner, id)
	}()
	waitUntilBlocked(t, ctx, db, blockerPID, result)
	select {
	case err := <-result:
		t.Fatalf("delete returned while the row lock was held: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if countLearningRows(t, db, "learning_records", id) != 0 {
		t.Fatal("delete did not remove the row after the lock was released")
	}
}

func waitUntilBlocked(t *testing.T, ctx context.Context, db *sql.DB, blockerPID int, result <-chan error) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		err := db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM pg_stat_activity
				WHERE datname = current_database() AND $1 = ANY(pg_blocking_pids(pid))
			)
		`, blockerPID).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		if blocked {
			return
		}
		select {
		case err := <-result:
			t.Fatalf("returned before the row lock blocked it: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
}
