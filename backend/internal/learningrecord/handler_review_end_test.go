package learningrecord

import (
	"database/sql"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

const webLearningRecordsPath = "/web/learning-records"
const reviewEndOrigin = "https://app.example"

func postReviewEnd(handler http.Handler, id, body, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, webLearningRecordsPath+"/"+id+"/review-end", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	return res
}

func decodeReviewEndStatus(t *testing.T, response *httptest.ResponseRecorder) map[string]json.RawMessage {
	t.Helper()
	return decodeWebRecordJSON[struct {
		Review map[string]json.RawMessage `json:"review"`
	}](t, response).Review
}

func TestWebReviewEndLifecycleHTTPIntegration(t *testing.T) {
	db := newIntegrationDB(t, reviewMigration)
	owner := listUser(t, db, 1)
	cookie := learningSession(t, db, owner, time.Now().Add(time.Hour))
	id := uuid.NewString()
	createdAt := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	now := createdAt.Add(336 * time.Hour)
	insertReviewRecord(t, db, id, owner, createdAt)
	handler := newReviewHTTP(t, db, func() time.Time { return now })

	save := func(body string) *httptest.ResponseRecorder {
		return postReview(t.Context(), handler, id, body, reviewEndOrigin, cookie)
	}
	if res := save(`{"stage":1,"result":"できた"}`); res.Code != http.StatusCreated {
		t.Fatalf("save stage 1 = %d %s", res.Code, res.Body)
	}
	history := func() string {
		var rows string
		err := db.QueryRow(`
			SELECT COALESCE(jsonb_agg(to_jsonb(review) ORDER BY stage), '[]'::jsonb)::text
			FROM learning_record_reviews AS review WHERE learning_record_id = $1
		`, id).Scan(&rows)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	detail := func() map[string]json.RawMessage {
		return decodeReviewEndStatus(t, listRequest(handler, http.MethodGet, webLearningRecordsPath+"/"+id, "", cookie))
	}
	due := func() []dueReview {
		return decodeWebRecordJSON[dueReviewsResponse](t, listRequest(handler, http.MethodGet, dueReviewsPath, "", cookie)).Records
	}
	checkStatus := func(got, want map[string]json.RawMessage) {
		t.Helper()
		if !maps.EqualFunc(got, want, func(a, b json.RawMessage) bool { return string(a) == string(b) }) {
			t.Fatalf("review = %v, want %v", got, want)
		}
	}
	checkEndedAt := func(want *time.Time) {
		t.Helper()
		var got sql.NullTime
		err := db.QueryRow("SELECT review_ended_at FROM learning_records WHERE id = $1", id).Scan(&got)
		if err != nil || got.Valid != (want != nil) || (want != nil && !got.Time.Equal(*want)) {
			t.Fatalf("review_ended_at = %+v, want %v, err = %v", got, want, err)
		}
	}

	before, beforeDue, beforeHistory := detail(), due(), history()
	if _, exists := before["ended"]; exists || len(beforeDue) != 1 || beforeDue[0].ID != id ||
		beforeDue[0].Stage != 2 || !beforeDue[0].DueAt.Equal(now) {
		t.Fatalf("before end: review = %v, due = %+v", before, beforeDue)
	}
	ended := maps.Clone(before)
	ended["ended"] = json.RawMessage("true")
	endedAt := now
	checkStatus(decodeReviewEndStatus(t, postReviewEnd(handler, id, `{"ended":true}`, reviewEndOrigin, cookie)), ended)
	checkEndedAt(&endedAt)
	checkStatus(detail(), ended)
	if got := due(); len(got) != 0 {
		t.Fatalf("ended record in due list: %+v", got)
	}
	for _, body := range []string{`{"stage":2,"result":"できた"}`, `{"stage":3,"result":"できた"}`} {
		checkListError(t, save(body), http.StatusConflict, "review_ended")
	}
	if got := history(); got != beforeHistory {
		t.Fatalf("history after end and rejected saves = %s, want %s", got, beforeHistory)
	}

	now = now.Add(time.Hour)
	checkStatus(decodeReviewEndStatus(t, postReviewEnd(handler, id, `{"ended":true}`, reviewEndOrigin, cookie)), ended)
	checkEndedAt(&endedAt)
	for range 2 {
		checkStatus(decodeReviewEndStatus(t, postReviewEnd(handler, id, `{"ended":false}`, reviewEndOrigin, cookie)), before)
		checkEndedAt(nil)
	}
	if got := due(); len(got) != 1 || got[0].ID != id || got[0].Stage != beforeDue[0].Stage ||
		!got[0].DueAt.Equal(beforeDue[0].DueAt) {
		t.Fatalf("due list after resume = %+v, want %+v", got, beforeDue)
	}
	if got := history(); got != beforeHistory {
		t.Fatalf("history after resume = %s, want %s", got, beforeHistory)
	}
	if res := save(`{"stage":2,"result":"できた"}`); res.Code != http.StatusCreated {
		t.Fatalf("save stage 2 after resume = %d %s", res.Code, res.Body)
	}
}

func TestWebReviewEndCompletedHTTPIntegration(t *testing.T) {
	db := newIntegrationDB(t, reviewMigration)
	owner := listUser(t, db, 1)
	now := time.Now()
	cookie := learningSession(t, db, owner, now.Add(time.Hour))
	id := uuid.NewString()
	insertReviewRecord(t, db, id, owner, now)
	if _, err := db.Exec(`
		INSERT INTO learning_record_reviews (learning_record_id, user_id, stage, result, saved_at)
		SELECT $1, $2, stage, 'できた', $3 FROM generate_series(1, 3) AS stage
	`, id, owner, now); err != nil {
		t.Fatal(err)
	}

	handler := newReviewHTTP(t, db, func() time.Time { return now })
	for _, res := range []*httptest.ResponseRecorder{
		postReviewEnd(handler, id, `{"ended":true}`, reviewEndOrigin, cookie),
		listRequest(handler, http.MethodGet, webLearningRecordsPath+"/"+id, "", cookie),
	} {
		got := decodeReviewEndStatus(t, res)
		if len(got) != 2 || string(got["completed"]) != "true" || string(got["ended"]) != "true" {
			t.Fatalf("completed ended review = %s", res.Body)
		}
	}
}

func TestLearningRecordListReviewEndedHTTPIntegration(t *testing.T) {
	db, handler, tokens := newListHTTP(t, reviewMigration)
	owner := listUser(t, db, 1)
	now := time.Now()
	cookie := learningSession(t, db, owner, now.Add(time.Hour))
	token, err := tokens.Issue(t.Context(), owner, "owner")
	if err != nil {
		t.Fatal(err)
	}
	endedID, activeID := uuid.NewString(), uuid.NewString()
	insertReviewRecord(t, db, endedID, owner, now)
	insertReviewRecord(t, db, activeID, owner, now)
	decodeReviewEndStatus(t, postReviewEnd(handler, endedID, `{"ended":true}`, reviewEndOrigin, cookie))

	for _, tc := range []struct {
		name, path, secret string
		cookie             *http.Cookie
	}{
		{"web", webLearningRecordsPath, "", cookie},
		{"bearer", "/learning-records", token.Secret, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := listRequest(handler, http.MethodGet, tc.path, tc.secret, tc.cookie)
			reply := decodeWebRecordJSON[struct {
				Records []map[string]json.RawMessage `json:"records"`
			}](t, res)
			flags := make(map[string]string)
			for _, record := range reply.Records {
				var id string
				if err := json.Unmarshal(record["id"], &id); err != nil {
					t.Fatal(err)
				}
				flags[id] = string(record["review_ended"])
			}
			if len(reply.Records) != 2 || !maps.Equal(flags, map[string]string{endedID: "true", activeID: ""}) {
				t.Fatalf("list = %s", res.Body)
			}
		})
	}
}

func TestWebReviewEndErrorsHTTPIntegration(t *testing.T) {
	db := newIntegrationDB(t, reviewMigration)
	owner, other := listUser(t, db, 1), listUser(t, db, 2)
	id, now := uuid.NewString(), time.Now()
	insertReviewRecord(t, db, id, owner, now)
	cookie := learningSession(t, db, owner, now.Add(time.Hour))
	otherCookie := learningSession(t, db, other, now.Add(time.Hour))
	handler := newReviewHTTP(t, db, func() time.Time { return now })
	const valid = `{"ended":true}`

	for _, tc := range []struct {
		name, id, body, origin string
		cookie                 *http.Cookie
		status                 int
		code                   string
	}{
		{"invalid_id", "bad-id", valid, reviewEndOrigin, cookie, 400, "invalid_record_id"},
		{"no_session", id, valid, reviewEndOrigin, nil, 401, "unauthorized"},
		{"other_owner", id, valid, reviewEndOrigin, otherCookie, 404, "record_not_found"},
		{"missing_record", uuid.NewString(), valid, reviewEndOrigin, cookie, 404, "record_not_found"},
		{"cross_origin", id, valid, "https://other.example", cookie, 403, "cross_origin_forbidden"},
		{"empty_body", id, "", reviewEndOrigin, cookie, 400, "invalid_json"},
		{"malformed_json", id, "{", reviewEndOrigin, cookie, 400, "invalid_json"},
		{"null_body", id, "null", reviewEndOrigin, cookie, 400, "invalid_json"},
		{"missing_field", id, "{}", reviewEndOrigin, cookie, 400, "invalid_json"},
		{"null_field", id, `{"ended":null}`, reviewEndOrigin, cookie, 400, "invalid_json"},
		{"wrong_type", id, `{"ended":"true"}`, reviewEndOrigin, cookie, 400, "invalid_json"},
		{"unknown_field", id, `{"ended":true,"extra":true}`, reviewEndOrigin, cookie, 400, "invalid_json"},
		{"extra_json", id, valid + " {}", reviewEndOrigin, cookie, 400, "invalid_json"},
		{"too_large", id, valid + strings.Repeat(" ", maxReviewBodyBytes-len(valid)+1), reviewEndOrigin, cookie, 400, "invalid_json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkListError(t, postReviewEnd(handler, tc.id, tc.body, tc.origin, tc.cookie), tc.status, tc.code)
		})
	}

	t.Run("database_error", func(t *testing.T) {
		if _, err := db.Exec("ALTER TABLE learning_records RENAME COLUMN review_ended_at TO test_review_ended_at"); err != nil {
			t.Fatal(err)
		}
		checkListError(t, postReviewEnd(handler, id, valid, reviewEndOrigin, cookie), 500, "internal_error")
	})
}
