package learningrecord

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

const reviewNotificationMigration = "000009_review_notification_days.up.sql"
const notificationAppURL = "https://app.example"

type reviewMailRecorder struct {
	mu    sync.Mutex
	mails []ReviewMail
	fail  func(ReviewMail) error
}

func (r *reviewMailRecorder) Send(_ context.Context, mail ReviewMail) error {
	r.mu.Lock()
	r.mails = append(r.mails, mail)
	r.mu.Unlock()
	if r.fail != nil {
		return r.fail(mail)
	}
	return nil
}

func notificationDelivery(sender ReviewMailSender) ReviewNotificationDelivery {
	return ReviewNotificationDelivery{Sender: sender, AppURL: notificationAppURL}
}

func TestSendDueReviewNotifications(t *testing.T) {
	// 08:00 JST on November 27 is still November 26 in UTC.
	morning := time.Date(2026, 11, 26, 23, 0, 0, 0, time.UTC)

	t.Run("same JST day and after restart", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
		verifiedNotificationEmail(t, db, userID, oldNotificationEmail, morning, nil)
		insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))

		service := New(db)
		assertNotificationMails(t, service, morning, map[string]int{oldNotificationEmail: 1})
		assertNotificationMails(t, service, morning.Add(time.Hour), nil)
		assertNotificationMails(t, New(db), morning, nil)
		assertNotificationRows(t, db, 1)
	})

	t.Run("next JST day at 07:59:59 and 08:00", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
		verifiedNotificationEmail(t, db, userID, oldNotificationEmail, morning, nil)
		insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-96*time.Hour))
		service := New(db)

		previousMorning := morning.Add(-24 * time.Hour)
		assertNotificationMails(t, service, previousMorning, map[string]int{oldNotificationEmail: 1})
		assertNotificationMails(t, service, morning.Add(-time.Second), nil)
		assertNotificationRows(t, db, 1)
		assertNotificationMails(t, service, morning, map[string]int{oldNotificationEmail: 1})
		assertNotificationRows(t, db, 2)

		var loggedAt time.Time
		err := db.QueryRow(`
			SELECT logged_at FROM review_notification_days
			WHERE user_id = $1 AND notified_on = DATE '2026-11-27'
		`, userID).Scan(&loggedAt)
		if err != nil || !loggedAt.Equal(morning) {
			t.Fatalf("JSTの2026-11-27の記録: logged_at=%v, err=%v", loggedAt, err)
		}
	})

	t.Run("no records, future deadline, or all stages saved", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		empty := listUser(t, db, 1)
		future := listUser(t, db, 2)
		completed := listUser(t, db, 3)
		verifiedNotificationEmail(t, db, empty, "empty@example.test", morning, nil)
		verifiedNotificationEmail(t, db, future, "future@example.test", morning, nil)
		verifiedNotificationEmail(t, db, completed, "completed@example.test", morning, nil)
		insertReviewRecord(t, db, uuid.NewString(), future, morning.Add(-firstReviewDelay+time.Second))
		insertNotificationReview(t, db, completed, morning.Add(-720*time.Hour), morning, 3)

		assertNotificationMails(t, New(db), morning, nil)
		assertNotificationRows(t, db, 0)
	})

	t.Run("counts next due stages per user at a noon startup", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		owner, other, future := listUser(t, db, 1), listUser(t, db, 2), listUser(t, db, 3)
		noon := morning.Add(4 * time.Hour)
		verifiedNotificationEmail(t, db, owner, oldNotificationEmail, morning, nil)
		verifiedNotificationEmail(t, db, other, newNotificationEmail, morning, nil)
		verifiedNotificationEmail(t, db, future, "future@example.test", morning, nil)
		insertReviewRecord(t, db, uuid.NewString(), owner, noon.Add(-72*time.Hour))
		insertNotificationReview(t, db, owner, noon.Add(-336*time.Hour), noon, 1)
		insertNotificationReview(t, db, owner, noon.Add(-720*time.Hour), noon, 2)
		insertNotificationReview(t, db, other, noon.Add(-336*time.Hour), noon, 1)
		insertNotificationReview(t, db, future, noon.Add(-720*time.Hour+time.Second), noon, 2)

		assertNotificationMails(t, New(db), noon, map[string]int{oldNotificationEmail: 3, newNotificationEmail: 1})
		var dueCount int
		err := db.QueryRow("SELECT due_count FROM review_notification_days WHERE user_id = $1", owner).Scan(&dueCount)
		if err != nil || dueCount != 3 {
			t.Fatalf("DBの期限到来件数 = %d, err = %v, want 3", dueCount, err)
		}
	})

	t.Run("each user's verified address", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		for i, email := range []string{oldNotificationEmail, newNotificationEmail} {
			userID := listUser(t, db, i+1)
			verifiedNotificationEmail(t, db, userID, email, morning, nil)
			for range i + 1 {
				insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
			}
		}

		assertNotificationMails(t, New(db), morning, map[string]int{oldNotificationEmail: 1, newNotificationEmail: 2})
		assertNotificationRows(t, db, 2)
	})

	t.Run("send failure leaves the same day retryable", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
		verifiedNotificationEmail(t, db, userID, oldNotificationEmail, morning, nil)
		insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
		sendFailure := errors.New("SMTP unavailable")
		sender := &reviewMailRecorder{fail: func(ReviewMail) error { return sendFailure }}
		service := New(db)
		delivery := notificationDelivery(sender)

		if err := service.SendDueReviewNotifications(t.Context(), morning, delivery); !errors.Is(err, sendFailure) {
			t.Fatalf("送信エラー = %v, want %v", err, sendFailure)
		}
		assertNotificationRows(t, db, 0)
		sender.fail = nil
		if err := service.SendDueReviewNotifications(t.Context(), morning, delivery); err != nil {
			t.Fatal(err)
		}
		if len(sender.mails) != 2 || sender.mails[0] != sender.mails[1] {
			t.Fatalf("初回と再送のメール = %+v", sender.mails)
		}
		assertRecordedNotificationMails(t, sender.mails[1:], map[string]int{oldNotificationEmail: 1})
		assertNotificationRows(t, db, 1)
	})

	t.Run("partial failure retries only the unrecorded user", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		users := []string{listUser(t, db, 1), listUser(t, db, 2)}
		slices.Sort(users)
		emails := []string{oldNotificationEmail, newNotificationEmail}
		for i, userID := range users {
			verifiedNotificationEmail(t, db, userID, emails[i], morning, nil)
			for range i + 1 {
				insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
			}
		}
		sendFailure := errors.New("SMTP rejected first user")
		sender := &reviewMailRecorder{fail: func(mail ReviewMail) error {
			if mail.To == emails[0] {
				return sendFailure
			}
			return nil
		}}
		service := New(db)
		delivery := notificationDelivery(sender)

		if err := service.SendDueReviewNotifications(t.Context(), morning, delivery); !errors.Is(err, sendFailure) {
			t.Fatalf("送信エラー = %v, want %v", err, sendFailure)
		}
		assertRecordedNotificationMails(t, sender.mails, map[string]int{emails[0]: 1, emails[1]: 2})
		assertNotificationRows(t, db, 1)
		var recordedUser string
		if err := db.QueryRow("SELECT user_id FROM review_notification_days").Scan(&recordedUser); err != nil || recordedUser != users[1] {
			t.Fatalf("記録したユーザー = %q, err = %v, want %q", recordedUser, err, users[1])
		}

		sender.fail = nil
		sender.mails = nil
		if err := service.SendDueReviewNotifications(t.Context(), morning, delivery); err != nil {
			t.Fatal(err)
		}
		assertRecordedNotificationMails(t, sender.mails, map[string]int{emails[0]: 1})
		assertNotificationRows(t, db, 2)
	})

	t.Run("SMTP unconfigured", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
		insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
		service := New(db)
		delivery := notificationDelivery(nil)
		var logs []string
		delivery.Logf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
		if err := service.SendDueReviewNotifications(t.Context(), morning, delivery); err != nil || len(logs) != 0 {
			t.Fatalf("配信対象がいないときのログ = %q, err = %v", logs, err)
		}
		verifiedNotificationEmail(t, db, userID, oldNotificationEmail, morning, nil)
		if err := service.SendDueReviewNotifications(t.Context(), morning.AddDate(0, 0, -1), delivery); err != nil || len(logs) != 0 {
			t.Fatalf("期限到来前のログ = %q, err = %v", logs, err)
		}
		if err := service.SendDueReviewNotifications(t.Context(), morning, delivery); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(logs, []string{"review notifications skipped: SMTP is not configured"}) {
			t.Fatalf("SMTP未設定時のログ = %q", logs)
		}
		assertNotificationRows(t, db, 0)
	})

	t.Run("recording failure after send logs possible resend", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
		verifiedNotificationEmail(t, db, userID, oldNotificationEmail, morning, nil)
		insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
		if _, err := db.Exec("ALTER TABLE review_notification_days ADD CONSTRAINT test_record_failure CHECK (due_count > 1)"); err != nil {
			t.Fatal(err)
		}

		service := New(db)
		sender := &reviewMailRecorder{}
		delivery := notificationDelivery(sender)
		var logs []string
		delivery.Logf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
		err := service.SendDueReviewNotifications(t.Context(), morning, delivery)
		if err == nil || len(logs) != 1 || !strings.Contains(logs[0], "may resend on the same day") {
			t.Fatalf("送信後の記録失敗: メール = %+v, ログ = %q, err = %v", sender.mails, logs, err)
		}
		assertRecordedNotificationMails(t, sender.mails, map[string]int{oldNotificationEmail: 1})
		assertNotificationRows(t, db, 0)
		if _, err := db.Exec("ALTER TABLE review_notification_days DROP CONSTRAINT test_record_failure"); err != nil {
			t.Fatal(err)
		}
		assertNotificationMails(t, service, morning, map[string]int{oldNotificationEmail: 1})
		assertNotificationRows(t, db, 1)
	})

	t.Run("concurrent runs", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
		verifiedNotificationEmail(t, db, userID, oldNotificationEmail, morning, nil)
		insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		started := make(chan struct{}, 2)
		release := make(chan struct{})
		sender := &reviewMailRecorder{fail: func(ReviewMail) error {
			started <- struct{}{}
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}}
		delivery := notificationDelivery(sender)
		results := make(chan error, 2)
		run := func() { results <- New(db).SendDueReviewNotifications(ctx, morning, delivery) }
		go run()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("初回の送信が始まらなかった")
		}
		go run()

		// Make the second run reach the lock while the first still has no day row.
		var waiting bool
		for !waiting {
			err := db.QueryRowContext(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM pg_stat_activity
					WHERE datname = current_database() AND wait_event_type = 'Lock'
					  AND query LIKE 'SELECT id FROM users WHERE id = $1 FOR UPDATE%'
				)
			`).Scan(&waiting)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
				t.Fatal("当日分を記録する前に別の送信が始まった")
			case <-time.After(5 * time.Millisecond):
			}
		}

		close(release)
		for range 2 {
			if err := <-results; err != nil {
				t.Error(err)
			}
		}
		assertRecordedNotificationMails(t, sender.mails, map[string]int{oldNotificationEmail: 1})
		assertNotificationRows(t, db, 1)
	})
}

func insertNotificationReview(t *testing.T, db *sql.DB, userID string, createdAt, now time.Time, savedStages int) {
	t.Helper()
	id := uuid.NewString()
	insertReviewRecord(t, db, id, userID, createdAt)
	if _, err := db.Exec(`
		INSERT INTO learning_record_reviews (learning_record_id, user_id, stage, result, saved_at)
		SELECT $1, $2, stage, 'できた', $3 FROM generate_series(1, $4) AS stage
	`, id, userID, now, savedStages); err != nil {
		t.Fatal(err)
	}
}

func verifiedNotificationEmail(t *testing.T, db *sql.DB, userID, email string, at time.Time, unsubscribedAt *time.Time) {
	t.Helper()
	if _, err := db.Exec(`
		INSERT INTO review_notification_emails (user_id, verified_email, verified_at, consented_at, updated_at, unsubscribed_at)
		VALUES ($1, $2, $3, $3, $3, $4)
	`, userID, email, at, unsubscribedAt); err != nil {
		t.Fatal(err)
	}
}

func assertNotificationMails(t *testing.T, service *Service, now time.Time, counts map[string]int) {
	t.Helper()
	sender := &reviewMailRecorder{}
	if err := service.SendDueReviewNotifications(t.Context(), now, notificationDelivery(sender)); err != nil {
		t.Fatal(err)
	}
	assertRecordedNotificationMails(t, sender.mails, counts)
}

func assertRecordedNotificationMails(t *testing.T, mails []ReviewMail, counts map[string]int) {
	t.Helper()
	if len(mails) != len(counts) {
		t.Fatalf("送信件数 = %d, want %d, メール = %+v", len(mails), len(counts), mails)
	}
	got := make(map[string]ReviewMail, len(mails))
	for _, mail := range mails {
		got[mail.To] = mail
	}
	want := make(map[string]ReviewMail, len(counts))
	for to, count := range counts {
		want[to] = ReviewMail{To: to, Subject: "復習のお知らせ", Body: notificationBody(count)}
	}
	if !maps.Equal(got, want) {
		t.Fatalf("送信メール = %+v, want %+v", got, want)
	}
}

func assertNotificationRows(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	var got int
	err := db.QueryRow("SELECT count(*) FROM review_notification_days").Scan(&got)
	if err != nil || got != want {
		t.Fatalf("通知記録の行数 = %d, err = %v, want %d", got, err, want)
	}
}

func notificationBody(count int) string {
	return fmt.Sprintf("期限到来の復習: %d件\r\n%s\r\n", count, notificationAppURL)
}

func newReviewNotificationDB(t *testing.T) *sql.DB {
	t.Helper()
	return newIntegrationDB(t, reviewMigration, reviewNotificationMigration, notificationEmailMigration, notificationUnsubscribeMigration)
}

func TestReviewNotificationUnsubscribe(t *testing.T) {
	morning := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	t.Run("stop after selection, keep stopped through confirmation, then resume the same day", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		f := newNotificationEmailTestWithDB(t, db, true)
		f.confirm(f.registerAndReadToken(oldNotificationEmail, f.cookie), "verified")
		insertReviewRecord(t, db, uuid.NewString(), f.userID, morning.Add(-firstReviewDelay))
		service := New(db)
		const notifiedOn = "2026-12-01"
		notifications, err := service.listDueReviewNotifications(t.Context(), morning, notifiedOn)
		if err != nil || len(notifications) != 1 || notifications[0].userID != f.userID {
			t.Fatalf("停止前の送信候補 = %+v, err = %v", notifications, err)
		}

		assertNotificationEmailStoppedAt(t, f.unsubscribe(true), f.now)
		sender := &reviewMailRecorder{}
		if err := service.sendReviewNotification(t.Context(), morning, notifiedOn, notifications[0], notificationDelivery(sender)); err != nil || len(sender.mails) != 0 {
			t.Fatalf("停止POST成功後の候補からの送信 = %+v, err = %v", sender.mails, err)
		}
		assertNotificationRows(t, db, 0)

		token := f.registerAndReadToken(newNotificationEmail, f.cookie)
		assertNotificationMails(t, service, morning, nil)
		f.confirm(token, "verified")
		assertNotificationMails(t, service, morning, nil)
		assertNotificationEmailStoppedAt(t, f.register(newNotificationEmail, f.cookie), f.now)
		assertNotificationMails(t, service, morning, nil)
		assertNotificationRows(t, db, 0)

		delivery := notificationDelivery(nil)
		delivery.Logf = func(format string, args ...any) {
			t.Errorf("停止ユーザーだけなのにログが出ました: %s", fmt.Sprintf(format, args...))
		}
		if err := service.SendDueReviewNotifications(t.Context(), morning, delivery); err != nil {
			t.Fatal(err)
		}

		state := decodeWebRecordJSON[notificationEmailState](t, f.unsubscribe(false))
		if state.UnsubscribedAt != nil {
			t.Fatalf("再開の応答 = %+v", state)
		}
		assertNotificationMails(t, service, morning, map[string]int{newNotificationEmail: 1})
		assertNotificationRows(t, db, 1)
	})

	t.Run("mixed recipients", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		f := newNotificationEmailTestWithDB(t, db, true)
		active := listUser(t, db, 2)
		pending := listUser(t, db, 3)
		unregistered := listUser(t, db, 4)
		const activeEmail = "active@example.test"
		verifiedNotificationEmail(t, db, f.userID, oldNotificationEmail, morning, &morning)
		verifiedNotificationEmail(t, db, active, activeEmail, morning, nil)
		f.registerAndReadToken(newNotificationEmail, learningSession(t, db, pending, time.Now().Add(time.Hour)))
		for i, userID := range []string{f.userID, active, pending, unregistered} {
			for range i + 1 {
				insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
			}
		}

		assertNotificationMails(t, New(db), morning, map[string]int{activeEmail: 2})
		assertNotificationRows(t, db, 1)
		var recordedUser string
		err := db.QueryRow("SELECT user_id FROM review_notification_days").Scan(&recordedUser)
		if err != nil || recordedUser != active {
			t.Fatalf("記録したユーザー = %q, err = %v, want %q", recordedUser, err, active)
		}
	})

	t.Run("ineligible users can become eligible later the same day", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		f := newNotificationEmailTestWithDB(t, db, true)
		pending := listUser(t, db, 2)
		stopped := listUser(t, db, 3)
		const stoppedEmail = "stopped@example.test"
		for i, userID := range []string{f.userID, pending, stopped} {
			for range i + 1 {
				insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
			}
		}
		pendingToken := f.registerAndReadToken(newNotificationEmail, learningSession(t, db, pending, time.Now().Add(time.Hour)))
		verifiedNotificationEmail(t, db, stopped, stoppedEmail, morning, &morning)

		service := New(db)
		assertNotificationMails(t, service, morning, nil)
		assertNotificationRows(t, db, 0)

		f.confirm(f.registerAndReadToken(oldNotificationEmail, f.cookie), "verified")
		f.confirm(pendingToken, "verified")
		if _, err := service.setNotificationEmailUnsubscribed(t.Context(), stopped, false); err != nil {
			t.Fatal(err)
		}
		assertNotificationMails(t, service, morning.Add(time.Minute), map[string]int{
			oldNotificationEmail: 1,
			newNotificationEmail: 2,
			stoppedEmail:         3,
		})
		assertNotificationRows(t, db, 3)
	})
}

func TestReviewNotificationRechecksVerifiedAddress(t *testing.T) {
	morning := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	const notifiedOn = "2026-12-01"

	for _, tc := range []struct {
		name  string
		query string
		want  map[string]int
	}{
		{name: "new address confirmed", want: map[string]int{newNotificationEmail: 1}},
		{
			name: "verified address cleared",
			query: `UPDATE review_notification_emails
				SET verified_email = NULL, verified_at = NULL, consented_at = NULL WHERE user_id = $1`,
		},
		{name: "address row deleted", query: "DELETE FROM review_notification_emails WHERE user_id = $1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newReviewNotificationDB(t)
			f := newNotificationEmailTestWithDB(t, db, true)
			verifiedNotificationEmail(t, db, f.userID, oldNotificationEmail, morning, nil)
			token := f.registerAndReadToken(newNotificationEmail, f.cookie)
			insertReviewRecord(t, db, uuid.NewString(), f.userID, morning.Add(-firstReviewDelay))
			service := New(db)
			notifications, err := service.listDueReviewNotifications(t.Context(), morning, notifiedOn)
			if err != nil || len(notifications) != 1 || notifications[0].userID != f.userID {
				t.Fatalf("宛先変更前の送信候補 = %+v, err = %v", notifications, err)
			}

			if tc.query == "" {
				f.confirm(token, "verified")
			} else if _, err := db.Exec(tc.query, f.userID); err != nil {
				t.Fatal(err)
			}

			sender := &reviewMailRecorder{}
			if err := service.sendReviewNotification(t.Context(), morning, notifiedOn, notifications[0], notificationDelivery(sender)); err != nil {
				t.Fatal(err)
			}
			assertRecordedNotificationMails(t, sender.mails, tc.want)
			assertNotificationRows(t, db, len(tc.want))
		})
	}
}

func TestReviewNotificationConcurrentConfirmationAndUnsubscribe(t *testing.T) {
	db := newReviewNotificationDB(t)
	f := newNotificationEmailTestWithDB(t, db, true)
	verifiedNotificationEmail(t, db, f.userID, oldNotificationEmail, f.now, nil)
	token := f.registerAndReadToken(newNotificationEmail, f.cookie)
	insertReviewRecord(t, db, uuid.NewString(), f.userID, f.now.Add(-firstReviewDelay))
	service := New(db)
	service.now = func() time.Time { return f.now }
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	started := make(chan struct{})
	release := make(chan struct{})
	sender := &reviewMailRecorder{fail: func(ReviewMail) error {
		close(started)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	results := make(chan error, 3)
	go func() {
		results <- service.SendDueReviewNotifications(ctx, f.now, notificationDelivery(sender))
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("日次送信が始まらなかった")
	}

	go func() {
		ok, err := service.confirmNotificationEmail(ctx, token)
		if err == nil && !ok {
			err = errors.New("確認リンクが無効になった")
		}
		results <- err
	}()
	go func() {
		_, err := service.setNotificationEmailUnsubscribed(ctx, f.userID, true)
		results <- err
	}()

	// Wait until both operations contend with the daily sender's locks.
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting int
		err := db.QueryRowContext(ctx, `
			SELECT count(*) FROM pg_stat_activity AS activity
			WHERE activity.datname = current_database() AND activity.wait_event_type = 'Lock'
			  AND (activity.query LIKE 'SELECT id FROM users WHERE id = $1 FOR UPDATE%'
			       OR activity.query LIKE '%WHERE pending_token_hash = $1 FOR UPDATE%')
			  AND EXISTS (
				SELECT 1 FROM pg_locks
				WHERE pid = activity.pid AND relation IN ('users'::regclass, 'review_notification_emails'::regclass)
			  )
		`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting == 2 {
			break
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("宛先確認と配信停止がロック待ちにならなかった")
		}
	}

	close(release)
	for range 3 {
		select {
		case err := <-results:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("日次送信・宛先確認・配信停止が完了しなかった")
		}
	}
	assertRecordedNotificationMails(t, sender.mails, map[string]int{oldNotificationEmail: 1})
	state, err := service.getNotificationEmail(ctx, f.userID)
	if err != nil || state.VerifiedEmail == nil || *state.VerifiedEmail != newNotificationEmail || state.UnsubscribedAt == nil {
		t.Fatalf("並行実行後の宛先と停止状態 = %+v, err = %v", state, err)
	}
	assertNotificationMails(t, service, f.now.AddDate(0, 0, 1), nil)
	assertNotificationRows(t, db, 1)
}
