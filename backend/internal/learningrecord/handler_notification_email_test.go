package learningrecord

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kushima-takeshi/code-learning-companion/backend/internal/auth"
	"github.com/kushima-takeshi/code-learning-companion/backend/internal/config"
)

const notificationEmailMigration = "000010_review_notification_emails.up.sql"
const notificationUnsubscribeMigration = "000011_review_notification_unsubscribe.up.sql"
const notificationUnsubscribePath = notificationEmailPath + "/unsubscribe"
const notificationEmailPath = "/web/notification-email"
const notificationAPIURL = "https://api.example"
const oldNotificationEmail = "old@example.test"
const newNotificationEmail = "new@example.test"

type notificationEmailTest struct {
	t      *testing.T
	db     *sql.DB
	now    time.Time
	userID string
	cookie *http.Cookie
	sender *reviewMailRecorder
	mux    *http.ServeMux
}

func newNotificationEmailTest(t *testing.T, configured bool) *notificationEmailTest {
	t.Helper()
	return newNotificationEmailTestWithDB(t, newIntegrationDB(t, notificationEmailMigration, notificationUnsubscribeMigration), configured)
}

func newNotificationEmailTestWithDB(t *testing.T, db *sql.DB, configured bool) *notificationEmailTest {
	t.Helper()
	f := &notificationEmailTest{
		t: t, db: db, now: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		userID: listUser(t, db, 1), sender: &reviewMailRecorder{}, mux: http.NewServeMux(),
	}
	f.cookie = learningSession(t, db, f.userID, time.Now().Add(time.Hour))
	service := New(db)
	service.now = func() time.Time { return f.now }
	login := auth.NewHandler(config.Config{CORSOrigin: notificationAppURL}, auth.NewStore(db))
	delivery := NotificationEmailDelivery{APIPublicURL: notificationAPIURL}
	if configured {
		delivery.Sender = f.sender
	}
	if err := NewHandler(service).RegisterWebRoutes(f.mux, login.RequireAPIAuth, notificationAppURL, delivery); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *notificationEmailTest) request(method, path, body, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, notificationAPIURL+path, strings.NewReader(body))
	req.Header.Set("Origin", origin)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	res := httptest.NewRecorder()
	f.mux.ServeHTTP(res, req)
	return res
}

func (f *notificationEmailTest) register(email string, cookie *http.Cookie) *httptest.ResponseRecorder {
	body, err := json.Marshal(map[string]string{"email": email})
	if err != nil {
		f.t.Fatal(err)
	}
	return f.request(http.MethodPost, notificationEmailPath, string(body), notificationAppURL, cookie)
}

func (f *notificationEmailTest) confirm(token, want string) {
	f.t.Helper()
	res := f.request(http.MethodGet, notificationEmailConfirmPath+"?token="+url.QueryEscape(token), "", "https://mail.example", nil)
	if res.Code != http.StatusFound || res.Header().Get("Location") != notificationAppURL+"/?notification_email="+want ||
		res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("Referrer-Policy") != "no-referrer" {
		f.t.Fatalf("確認の応答: %d %v, want %s", res.Code, res.Header(), want)
	}
	if token != "" && strings.Contains(res.Body.String(), token) {
		f.t.Fatal("確認の応答本文にトークンが含まれる")
	}
}

func (f *notificationEmailTest) registerAndReadToken(email string, cookie *http.Cookie) string {
	f.t.Helper()
	before := len(f.sender.mails)
	res := f.register(email, cookie)
	state := decodeWebRecordJSON[notificationEmailState](f.t, res)
	if state.PendingEmail == nil || *state.PendingEmail != email || state.PendingExpiresAt == nil ||
		!state.PendingExpiresAt.Equal(f.now.Add(24*time.Hour)) || len(f.sender.mails) != before+1 {
		f.t.Fatalf("確認待ちの宛先・期限・送信件数が違います: %s, mails = %d", res.Body, len(f.sender.mails))
	}
	return f.lastToken(email)
}

func (f *notificationEmailTest) lastToken(email string) string {
	f.t.Helper()
	mail := f.sender.mails[len(f.sender.mails)-1]
	lines := strings.Split(strings.TrimSpace(mail.Body), "\r\n")
	if len(lines) != 3 || !strings.Contains(lines[2], "24時間") || mail.To != email {
		f.t.Fatal("確認メールの宛先または本文が違います")
	}
	u, err := url.Parse(lines[1])
	if err != nil || u.Scheme+"://"+u.Host != notificationAPIURL || u.Path != notificationEmailConfirmPath {
		f.t.Fatal("確認リンクが公開APIを指していません")
	}
	token := u.Query().Get("token")
	if raw, err := hex.DecodeString(token); err != nil || len(raw) != 32 {
		f.t.Fatal("確認トークンは32バイトのhexではありません")
	}
	return token
}

func (f *notificationEmailTest) getState(cookie *http.Cookie) *httptest.ResponseRecorder {
	return f.request(http.MethodGet, notificationEmailPath, "", notificationAppURL, cookie)
}

func TestNotificationEmailHTTPIntegration(t *testing.T) {
	t.Run("single use and original consent time", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		token := f.registerAndReadToken(oldNotificationEmail, f.cookie)
		registeredAt := f.now
		f.now = f.now.Add(time.Hour)
		f.confirm(token, "verified")
		first := f.getState(f.cookie)
		state := decodeWebRecordJSON[notificationEmailState](t, first)
		if state.VerifiedEmail == nil || *state.VerifiedEmail != oldNotificationEmail ||
			state.VerifiedAt == nil || !state.VerifiedAt.Equal(f.now) ||
			state.ConsentedAt == nil || !state.ConsentedAt.Equal(registeredAt) ||
			state.PendingEmail != nil || state.PendingExpiresAt != nil {
			t.Fatalf("確認済み状態が違います: %s", first.Body)
		}
		f.now = f.now.Add(time.Hour)
		f.confirm(token, "invalid")
		if second := f.getState(f.cookie); second.Code != http.StatusOK || first.Body.String() != second.Body.String() {
			t.Fatalf("リンク再使用後に状態が変わりました: %s", second.Body)
		}
	})

	t.Run("concurrent clicks confirm only once", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		token := f.registerAndReadToken(oldNotificationEmail, f.cookie)
		start := make(chan struct{})
		responses := make(chan *httptest.ResponseRecorder, 2)
		for range 2 {
			go func() {
				<-start
				responses <- f.request(http.MethodGet, notificationEmailConfirmPath+"?token="+token, "", "", nil)
			}()
		}
		close(start)
		locations := make(map[string]int)
		for range 2 {
			res := <-responses
			if res.Code != http.StatusFound {
				t.Errorf("同時クリックの応答 = %d, want 302", res.Code)
			}
			locations[res.Header().Get("Location")]++
		}
		if locations[notificationAppURL+"/?notification_email=verified"] != 1 ||
			locations[notificationAppURL+"/?notification_email=invalid"] != 1 {
			t.Fatalf("同時クリックのリダイレクト = %v", locations)
		}
	})

	t.Run("strict 24 hour expiry", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		token := f.registerAndReadToken(oldNotificationEmail, f.cookie)
		f.now = f.now.Add(24 * time.Hour)
		f.confirm(token, "invalid")
		f.now = f.now.Add(time.Second)
		f.confirm(token, "invalid")
		state := decodeWebRecordJSON[notificationEmailState](t, f.getState(f.cookie))
		if state.VerifiedEmail != nil {
			t.Fatal("期限切れのアドレスが確認済みになりました")
		}
		token = f.registerAndReadToken(oldNotificationEmail, f.cookie)
		f.now = f.now.Add(24*time.Hour - time.Nanosecond)
		f.confirm(token, "verified")
	})

	t.Run("address change retains verified state and invalidates previous pending token", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		original := f.registerAndReadToken(oldNotificationEmail, f.cookie)
		f.confirm(original, "verified")
		first := decodeWebRecordJSON[notificationEmailState](t, f.getState(f.cookie))

		f.now = f.now.Add(time.Hour)
		stale := f.registerAndReadToken("replaced@example.test", f.cookie)
		current := f.registerAndReadToken(newNotificationEmail, f.cookie)
		f.confirm(stale, "invalid")
		pending := decodeWebRecordJSON[notificationEmailState](t, f.getState(f.cookie))
		if pending.VerifiedEmail == nil || *pending.VerifiedEmail != oldNotificationEmail ||
			pending.VerifiedAt == nil || !pending.VerifiedAt.Equal(*first.VerifiedAt) ||
			pending.ConsentedAt == nil || !pending.ConsentedAt.Equal(*first.ConsentedAt) ||
			pending.PendingEmail == nil || *pending.PendingEmail != newNotificationEmail {
			t.Fatal("差し替え後の確認済みまたは確認待ちが違います")
		}
		registeredAt := f.now
		f.now = f.now.Add(time.Hour)
		f.confirm(current, "verified")
		f.confirm(stale, "invalid")
		f.confirm(original, "invalid")
		verified := decodeWebRecordJSON[notificationEmailState](t, f.getState(f.cookie))
		if verified.VerifiedEmail == nil || *verified.VerifiedEmail != newNotificationEmail ||
			verified.ConsentedAt == nil || !verified.ConsentedAt.Equal(registeredAt) ||
			verified.PendingEmail != nil {
			t.Fatal("新しい確認済みアドレスまたは同意時刻が違います")
		}
	})

	t.Run("resend and already verified registration", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		stale := f.registerAndReadToken(oldNotificationEmail, f.cookie)
		f.now = f.now.Add(time.Hour)
		current := f.registerAndReadToken(oldNotificationEmail, f.cookie)
		f.confirm(stale, "invalid")
		f.confirm(current, "verified")
		verified := f.getState(f.cookie)
		pending := f.registerAndReadToken(newNotificationEmail, f.cookie)
		f.now = f.now.Add(time.Hour)
		res := f.register(oldNotificationEmail, f.cookie)
		if res.Code != http.StatusOK || res.Body.String() != verified.Body.String() || len(f.sender.mails) != 3 {
			t.Fatalf("確認待ちの取り消し後の状態または送信件数が違います: %d %s, mails = %d", res.Code, res.Body, len(f.sender.mails))
		}
		f.confirm(pending, "invalid")
		after := f.getState(f.cookie)
		if after.Code != http.StatusOK || after.Body.String() != verified.Body.String() {
			t.Fatalf("取り消したリンクを開いた後の状態が違います: %d %s", after.Code, after.Body)
		}
		f.now = f.now.Add(time.Hour)
		res = f.register(oldNotificationEmail, f.cookie)
		if res.Code != http.StatusOK || res.Body.String() != verified.Body.String() || len(f.sender.mails) != 3 {
			t.Fatalf("確認待ちのない再登録で状態または送信件数が変わりました: %d %s, mails = %d", res.Code, res.Body, len(f.sender.mails))
		}
	})

	t.Run("Web session ownership and origin protection", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		checkListError(t, f.getState(nil), http.StatusUnauthorized, "unauthorized")
		checkListError(t, f.register(oldNotificationEmail, nil), http.StatusUnauthorized, "unauthorized")
		foreign := f.request(http.MethodPost, notificationEmailPath, `{"email":"foreign@example.test"}`, "https://other.example", f.cookie)
		checkListError(t, foreign, http.StatusForbidden, "cross_origin_forbidden")
		if len(f.sender.mails) != 0 {
			t.Fatal("認証・オリジン違反で確認メールが送信されました")
		}

		other := learningSession(t, f.db, listUser(t, f.db, 2), time.Now().Add(time.Hour))
		otherToken := f.registerAndReadToken("other@example.test", other)
		f.confirm(otherToken, "verified")
		otherBefore := f.getState(other)
		if res := f.getState(f.cookie); res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != "{}" {
			t.Fatalf("別ユーザーが本人の状態を取得しました: %d %s", res.Code, res.Body)
		}
		f.confirm(f.registerAndReadToken(oldNotificationEmail, f.cookie), "verified")
		if otherAfter := f.getState(other); otherAfter.Code != http.StatusOK || otherBefore.Body.String() != otherAfter.Body.String() {
			t.Fatalf("別ユーザーの登録・確認で本人の状態が変わりました: %s", otherAfter.Body)
		}
	})

	t.Run("only SHA-256 is stored and secret is absent from JSON", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		res := f.register(oldNotificationEmail, f.cookie)
		decodeWebRecordJSON[notificationEmailState](t, res)
		token := f.lastToken(oldNotificationEmail)
		wantHash := sha256.Sum256([]byte(token))
		var hash []byte
		var consentedAt time.Time
		var hasPlaintext bool
		err := f.db.QueryRow(`
			SELECT pending_token_hash, pending_consented_at, strpos(row_to_json(email)::text, $2) > 0
			FROM review_notification_emails AS email WHERE user_id = $1
		`, f.userID, token).Scan(&hash, &consentedAt, &hasPlaintext)
		if err != nil || hasPlaintext || !bytes.Equal(hash, wantHash[:]) || !consentedAt.Equal(f.now) {
			t.Fatalf("DBのハッシュ・同意時刻が違います: err=%v, consented_at=%v", err, consentedAt)
		}
		for _, response := range []*httptest.ResponseRecorder{res, f.getState(f.cookie)} {
			object := decodeWebRecordJSON[map[string]json.RawMessage](t, response)
			if len(object) != 2 || object["pending_email"] == nil || object["pending_expires_at"] == nil ||
				bytes.Contains(response.Body.Bytes(), []byte(token)) {
				t.Fatal("APIは確認待ちの宛先と期限だけを返す必要があります")
			}
		}
		f.confirm(token, "verified")
		if err := f.db.QueryRow("SELECT pending_token_hash FROM review_notification_emails WHERE user_id = $1", f.userID).Scan(&hash); err != nil || hash != nil {
			t.Fatalf("確認後のハッシュが消えていません: err=%v", err)
		}
	})

	t.Run("invalid inputs do not send", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		for _, email := range []string{"", "Name <user@example.test>", "a@example.test, b@example.test", "a@example.test\r\nBcc: b@example.test"} {
			checkListError(t, f.register(email, f.cookie), http.StatusBadRequest, "invalid_email")
		}
		for _, body := range []string{"{", "null", `{"email":"a@example.test","user_id":"other"}`, `{"email":"a@example.test"} {}`} {
			res := f.request(http.MethodPost, notificationEmailPath, body, notificationAppURL, f.cookie)
			checkListError(t, res, http.StatusBadRequest, "invalid_json")
		}
		if len(f.sender.mails) != 0 {
			t.Fatal("不正な入力で確認メールが送信されました")
		}
	})

	t.Run("SMTP unconfigured leaves no pending registration", func(t *testing.T) {
		f := newNotificationEmailTest(t, false)
		checkListError(t, f.register(oldNotificationEmail, f.cookie), http.StatusServiceUnavailable, "notification_email_unconfigured")
		var count int
		if err := f.db.QueryRow("SELECT count(*) FROM review_notification_emails").Scan(&count); err != nil || count != 0 {
			t.Fatalf("未設定時の登録行 = %d, err = %v", count, err)
		}
	})

	t.Run("SMTP failure rolls back new token and preserves earlier pending", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		previous := f.registerAndReadToken(oldNotificationEmail, f.cookie)
		f.sender.fail = func(ReviewMail) error { return errors.New("SMTP failed") }
		checkListError(t, f.register(newNotificationEmail, f.cookie), http.StatusBadGateway, "notification_email_send_failed")
		f.confirm(f.lastToken(newNotificationEmail), "invalid")
		f.confirm(previous, "verified")
	})

	t.Run("missing token and HEAD do not confirm", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		f.confirm("", "invalid")
		token := f.registerAndReadToken(oldNotificationEmail, f.cookie)
		res := f.request(http.MethodHead, notificationEmailConfirmPath+"?token="+token, "", "", nil)
		if res.Code != http.StatusMethodNotAllowed {
			t.Fatalf("HEADの応答 = %d, want 405", res.Code)
		}
		f.confirm(token, "verified")
	})

	t.Run("confirmation error preserves token for retry", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		token := f.registerAndReadToken(oldNotificationEmail, f.cookie)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, notificationAPIURL+notificationEmailConfirmPath+"?token="+url.QueryEscape(token), nil)
		res := httptest.NewRecorder()
		f.mux.ServeHTTP(res, req)
		if res.Code != http.StatusFound || res.Header().Get("Location") != notificationAppURL+"/?notification_email=error" {
			t.Fatalf("確認の内部エラー時の応答が違います: %d %v", res.Code, res.Header())
		}

		f.confirm(token, "verified")
	})
}

func (f *notificationEmailTest) unsubscribe(value bool) *httptest.ResponseRecorder {
	body := `{"unsubscribed":false}`
	if value {
		body = `{"unsubscribed":true}`
	}
	return f.request(http.MethodPost, notificationUnsubscribePath, body, notificationAppURL, f.cookie)
}

func TestNotificationEmailUnsubscribeHTTPIntegration(t *testing.T) {
	t.Run("stop and resume are idempotent and isolated to the session owner", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		f.confirm(f.registerAndReadToken(oldNotificationEmail, f.cookie), "verified")
		other := learningSession(t, f.db, listUser(t, f.db, 2), time.Now().Add(time.Hour))
		f.confirm(f.registerAndReadToken(newNotificationEmail, other), "verified")
		otherBefore := f.getState(other).Body.String()

		stoppedAt := f.now.Add(time.Hour)
		f.now = stoppedAt
		stop := f.unsubscribe(true)
		assertNotificationEmailStoppedAt(t, stop, stoppedAt)
		if got := f.getState(f.cookie).Body.String(); got != stop.Body.String() {
			t.Fatalf("GET = %s, 停止の応答 = %s", got, stop.Body)
		}
		f.now = f.now.Add(time.Hour)
		assertNotificationEmailStoppedAt(t, f.unsubscribe(true), stoppedAt)
		var updatedAt time.Time
		if err := f.db.QueryRow("SELECT updated_at FROM review_notification_emails WHERE user_id = $1", f.userID).Scan(&updatedAt); err != nil || !updatedAt.Equal(stoppedAt) {
			t.Fatalf("停止の再送後の updated_at = %v, err = %v", updatedAt, err)
		}
		for _, response := range []*httptest.ResponseRecorder{f.unsubscribe(false), f.getState(f.cookie), f.unsubscribe(false)} {
			state := decodeWebRecordJSON[map[string]json.RawMessage](t, response)
			if _, exists := state["unsubscribed_at"]; exists || string(state["verified_email"]) != `"old@example.test"` {
				t.Fatalf("再開後の状態 = %s", response.Body)
			}
		}
		if otherAfter := f.getState(other).Body.String(); otherAfter != otherBefore {
			t.Fatalf("別ユーザーの状態が変わりました: %s", otherAfter)
		}
	})

	t.Run("requires verification for either setting", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		for _, value := range []bool{true, false} {
			checkListError(t, f.unsubscribe(value), http.StatusConflict, "notification_email_not_verified")
		}
		f.registerAndReadToken(oldNotificationEmail, f.cookie)
		for _, value := range []bool{true, false} {
			checkListError(t, f.unsubscribe(value), http.StatusConflict, "notification_email_not_verified")
		}
	})

	t.Run("validates JSON session and origin", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		const valid = `{"unsubscribed":true}`
		res := f.request(http.MethodPost, notificationUnsubscribePath, valid, notificationAppURL, nil)
		checkListError(t, res, http.StatusUnauthorized, "unauthorized")
		res = f.request(http.MethodPost, notificationUnsubscribePath, valid, "https://foreign.example", f.cookie)
		checkListError(t, res, http.StatusForbidden, "cross_origin_forbidden")
		for _, body := range []string{"", "null", "{}", `{"unsubscribed":null}`, `{"unsubscribed":"true"}`,
			`{"unsubscribed":true,"user_id":"other"}`, valid + " {}", valid + strings.Repeat(" ", maxNotificationEmailBodyBytes)} {
			res := f.request(http.MethodPost, notificationUnsubscribePath, body, notificationAppURL, f.cookie)
			checkListError(t, res, http.StatusBadRequest, "invalid_json")
		}

		if _, err := f.db.Exec("ALTER TABLE review_notification_emails RENAME COLUMN unsubscribed_at TO test_unsubscribed_at"); err != nil {
			t.Fatal(err)
		}
		checkListError(t, f.unsubscribe(true), http.StatusInternalServerError, "internal_error")
	})

	t.Run("stopping preserves pending confirmation and registration cannot resume", func(t *testing.T) {
		f := newNotificationEmailTest(t, true)
		f.confirm(f.registerAndReadToken(oldNotificationEmail, f.cookie), "verified")
		token := f.registerAndReadToken(newNotificationEmail, f.cookie)
		pendingBefore := decodeWebRecordJSON[notificationEmailState](t, f.getState(f.cookie))
		f.now = f.now.Add(time.Hour)
		stoppedAt := f.now
		state := assertNotificationEmailStoppedAt(t, f.unsubscribe(true), stoppedAt)
		if state.PendingEmail == nil || *state.PendingEmail != newNotificationEmail ||
			state.PendingExpiresAt == nil || !state.PendingExpiresAt.Equal(*pendingBefore.PendingExpiresAt) {
			t.Fatalf("停止で確認待ちが変わりました: %+v", state)
		}
		f.confirm(token, "verified")
		state = assertNotificationEmailStoppedAt(t, f.getState(f.cookie), stoppedAt)
		if state.VerifiedEmail == nil || *state.VerifiedEmail != newNotificationEmail || state.PendingEmail != nil {
			t.Fatalf("確認後の状態 = %+v", state)
		}

		state = assertNotificationEmailStoppedAt(t, f.register(oldNotificationEmail, f.cookie), stoppedAt)
		if state.PendingEmail == nil || *state.PendingEmail != oldNotificationEmail {
			t.Fatalf("停止中の再登録後の状態 = %+v", state)
		}
		f.confirm(f.lastToken(oldNotificationEmail), "verified")
		state = assertNotificationEmailStoppedAt(t, f.getState(f.cookie), stoppedAt)
		if state.VerifiedEmail == nil || *state.VerifiedEmail != oldNotificationEmail {
			t.Fatalf("再登録したアドレスの確認後の状態 = %+v", state)
		}
		f.registerAndReadToken(newNotificationEmail, f.cookie)
		sent := len(f.sender.mails)
		state = assertNotificationEmailStoppedAt(t, f.register(oldNotificationEmail, f.cookie), stoppedAt)
		if state.PendingEmail != nil || len(f.sender.mails) != sent {
			t.Fatalf("確認済みアドレスの再登録後の状態 = %+v, メール = %d", state, len(f.sender.mails))
		}
		assertNotificationEmailStoppedAt(t, f.register(oldNotificationEmail, f.cookie), stoppedAt)
	})
}

func assertNotificationEmailStoppedAt(t *testing.T, res *httptest.ResponseRecorder, want time.Time) notificationEmailState {
	t.Helper()
	state := decodeWebRecordJSON[notificationEmailState](t, res)
	if state.UnsubscribedAt == nil || !state.UnsubscribedAt.Equal(want) {
		t.Fatalf("停止時刻 = %v, want %v", state.UnsubscribedAt, want)
	}
	return state
}
