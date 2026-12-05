package learningrecord

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

const reviewNotificationMigration = "000009_review_notification_days.up.sql"
const notificationAppURL = "https://app.example"
const notificationTo = "review@example.test"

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
	return ReviewNotificationDelivery{Sender: sender, To: notificationTo, AppURL: notificationAppURL}
}

func TestSendDueReviewNotifications(t *testing.T) {
	// 08:00 JST on November 27 is still November 26 in UTC.
	morning := time.Date(2026, 11, 26, 23, 0, 0, 0, time.UTC)

	t.Run("same JST day and after restart", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
		insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))

		service := New(db)
		assertNotificationMails(t, service, morning, 1)
		assertNotificationMails(t, service, morning.Add(time.Hour))
		assertNotificationMails(t, New(db), morning)
		assertNotificationRows(t, db, 1)
	})

	t.Run("next JST day at 07:59:59 and 08:00", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
		insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-96*time.Hour))
		service := New(db)

		previousMorning := morning.Add(-24 * time.Hour)
		assertNotificationMails(t, service, previousMorning, 1)
		assertNotificationMails(t, service, morning.Add(-time.Second))
		assertNotificationRows(t, db, 1)
		assertNotificationMails(t, service, morning, 1)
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
		listUser(t, db, 1)
		future := listUser(t, db, 2)
		completed := listUser(t, db, 3)
		insertReviewRecord(t, db, uuid.NewString(), future, morning.Add(-firstReviewDelay+time.Second))
		insertNotificationReview(t, db, completed, morning.Add(-720*time.Hour), morning, 3)

		assertNotificationMails(t, New(db), morning)
		assertNotificationRows(t, db, 0)
	})

	t.Run("counts next due stages per user at a noon startup", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		owner, other, future := listUser(t, db, 1), listUser(t, db, 2), listUser(t, db, 3)
		noon := morning.Add(4 * time.Hour)
		insertReviewRecord(t, db, uuid.NewString(), owner, noon.Add(-72*time.Hour))
		insertNotificationReview(t, db, owner, noon.Add(-336*time.Hour), noon, 1)
		insertNotificationReview(t, db, owner, noon.Add(-720*time.Hour), noon, 2)
		insertNotificationReview(t, db, other, noon.Add(-336*time.Hour), noon, 1)
		insertNotificationReview(t, db, future, noon.Add(-720*time.Hour+time.Second), noon, 2)

		assertNotificationMails(t, New(db), noon, 1, 3)
		var dueCount int
		err := db.QueryRow("SELECT due_count FROM review_notification_days WHERE user_id = $1", owner).Scan(&dueCount)
		if err != nil || dueCount != 3 {
			t.Fatalf("DBの期限到来件数 = %d, err = %v, want 3", dueCount, err)
		}
	})

	t.Run("only configured recipient", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		for i := 1; i <= 2; i++ {
			userID := listUser(t, db, i)
			insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
			_, err := db.Exec(`
				INSERT INTO review_notification_emails (user_id, verified_email, verified_at, consented_at, updated_at)
				VALUES ($1, 'verified@example.test', $2, $2, $2)
			`, userID, morning)
			if err != nil {
				t.Fatal(err)
			}
		}
		sender := &reviewMailRecorder{}
		delivery := notificationDelivery(sender)
		delivery.To = "configured@example.test"
		if err := New(db).SendDueReviewNotifications(t.Context(), morning, delivery); err != nil {
			t.Fatal(err)
		}
		if len(sender.mails) != 2 {
			t.Fatalf("送信件数 = %d, want 2", len(sender.mails))
		}
		for _, mail := range sender.mails {
			if mail.To != delivery.To {
				t.Errorf("宛先 = %q, want %q", mail.To, delivery.To)
			}
		}
		assertNotificationRows(t, db, 2)
	})

	t.Run("send failure leaves the same day retryable", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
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
		assertNotificationRows(t, db, 1)
	})

	t.Run("partial failure retries only the unrecorded user", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		users := []string{listUser(t, db, 1), listUser(t, db, 2)}
		slices.Sort(users)
		for i, userID := range users {
			for range i + 1 {
				insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
			}
		}
		sendFailure := errors.New("SMTP rejected first user")
		sender := &reviewMailRecorder{fail: func(mail ReviewMail) error {
			if mail.Body == notificationBody(1) {
				return sendFailure
			}
			return nil
		}}
		service := New(db)
		delivery := notificationDelivery(sender)

		if err := service.SendDueReviewNotifications(t.Context(), morning, delivery); !errors.Is(err, sendFailure) {
			t.Fatalf("送信エラー = %v, want %v", err, sendFailure)
		}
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
		if len(sender.mails) != 1 || sender.mails[0].Body != notificationBody(1) {
			t.Fatalf("再送メール = %+v, want 期限到来1件のメール1通", sender.mails)
		}
		assertNotificationRows(t, db, 2)
	})

	t.Run("SMTP or recipient unconfigured", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
		insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
		service := New(db)
		sender := &reviewMailRecorder{}

		for _, tc := range []struct {
			name     string
			delivery ReviewNotificationDelivery
		}{
			{name: "missing sender", delivery: notificationDelivery(nil)},
			{name: "missing recipient", delivery: ReviewNotificationDelivery{Sender: sender}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var logs []string
				tc.delivery.Logf = func(format string, args ...any) {
					logs = append(logs, fmt.Sprintf(format, args...))
				}
				if err := service.SendDueReviewNotifications(t.Context(), morning.AddDate(0, 0, -1), tc.delivery); err != nil || len(logs) != 0 {
					t.Fatalf("期限到来前のログ = %q, err = %v", logs, err)
				}
				if err := service.SendDueReviewNotifications(t.Context(), morning, tc.delivery); err != nil {
					t.Fatal(err)
				}
				if len(logs) != 1 || !strings.Contains(logs[0], "skipped") || len(sender.mails) != 0 {
					t.Fatalf("未設定時のログ = %q, メール = %+v", logs, sender.mails)
				}
				assertNotificationRows(t, db, 0)
			})
		}
	})

	t.Run("recording failure after send logs possible resend", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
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
		if err == nil || len(sender.mails) != 1 || len(logs) != 1 || !strings.Contains(logs[0], "may resend on the same day") {
			t.Fatalf("送信後の記録失敗: メール = %+v, ログ = %q, err = %v", sender.mails, logs, err)
		}
		assertNotificationRows(t, db, 0)
		if _, err := db.Exec("ALTER TABLE review_notification_days DROP CONSTRAINT test_record_failure"); err != nil {
			t.Fatal(err)
		}
		assertNotificationMails(t, service, morning, 1)
		assertNotificationRows(t, db, 1)
	})

	t.Run("concurrent runs", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		userID := listUser(t, db, 1)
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
		if len(sender.mails) != 1 {
			t.Fatalf("並行実行の送信件数 = %d, want 1", len(sender.mails))
		}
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

func assertNotificationMails(t *testing.T, service *Service, now time.Time, counts ...int) {
	t.Helper()
	sender := &reviewMailRecorder{}
	err := service.SendDueReviewNotifications(t.Context(), now, notificationDelivery(sender))
	if err != nil || len(sender.mails) != len(counts) {
		t.Fatalf("送信件数 = %d, err = %v, want %d", len(sender.mails), err, len(counts))
	}
	var got, want []string
	for _, mail := range sender.mails {
		if mail.Subject != "復習のお知らせ" || mail.To != notificationTo {
			t.Fatalf("メールの件名または宛先: %+v", mail)
		}
		got = append(got, mail.Body)
	}
	for _, count := range counts {
		want = append(want, notificationBody(count))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("メール本文 = %q, want %q", got, want)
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
		assertNotificationMails(t, service, morning)
		f.confirm(token, "verified")
		assertNotificationMails(t, service, morning)
		assertNotificationEmailStoppedAt(t, f.register(newNotificationEmail, f.cookie), f.now)
		assertNotificationMails(t, service, morning)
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
		assertNotificationMails(t, service, morning, 1)
		assertNotificationRows(t, db, 1)
	})

	t.Run("mixed recipients still use the configured address", func(t *testing.T) {
		db := newReviewNotificationDB(t)
		f := newNotificationEmailTestWithDB(t, db, true)
		active := listUser(t, db, 2)
		pending := listUser(t, db, 3)
		unregistered := listUser(t, db, 4)
		for _, userID := range []string{f.userID, active} {
			cookie := learningSession(t, db, userID, time.Now().Add(time.Hour))
			f.confirm(f.registerAndReadToken(oldNotificationEmail, cookie), "verified")
		}
		f.registerAndReadToken(newNotificationEmail, learningSession(t, db, pending, time.Now().Add(time.Hour)))
		assertNotificationEmailStoppedAt(t, f.unsubscribe(true), f.now)
		for i, userID := range []string{f.userID, active, pending, unregistered} {
			for range i + 1 {
				insertReviewRecord(t, db, uuid.NewString(), userID, morning.Add(-firstReviewDelay))
			}
		}

		assertNotificationMails(t, New(db), morning, 2, 3, 4)
		assertNotificationRows(t, db, 3)
		var stoppedRecorded bool
		err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM review_notification_days WHERE user_id = $1)", f.userID).Scan(&stoppedRecorded)
		if err != nil || stoppedRecorded {
			t.Fatalf("停止ユーザーの当日記録 = %v, err = %v", stoppedRecorded, err)
		}
	})
}
