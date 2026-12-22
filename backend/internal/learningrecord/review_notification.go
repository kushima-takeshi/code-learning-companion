package learningrecord

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"
)

type ReviewMail struct {
	To      string
	Subject string
	Body    string
}

type ReviewMailSender interface {
	Send(ctx context.Context, mail ReviewMail) error
}

type ReviewNotificationDelivery struct {
	Sender ReviewMailSender
	AppURL string
	Logf   func(string, ...any)
}

type reviewNotification struct {
	userID   string
	dueCount int
}

// SendDueReviewNotifications records each user's JST day after SMTP accepts the message.
func (s *Service) SendDueReviewNotifications(ctx context.Context, now time.Time, delivery ReviewNotificationDelivery) error {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		return fmt.Errorf("load review notification time zone: %w", err)
	}
	localNow := now.In(tokyo)
	if localNow.Hour() < 8 {
		return nil
	}

	notifiedOn := localNow.Format(time.DateOnly)
	notifications, err := s.listDueReviewNotifications(ctx, now, notifiedOn)
	if err != nil || len(notifications) == 0 {
		return err
	}
	if delivery.Logf == nil {
		delivery.Logf = log.Printf
	}
	if delivery.Sender == nil {
		delivery.Logf("review notifications skipped: SMTP is not configured")
		return nil
	}

	var sendErr error
	for _, notification := range notifications {
		if ctx.Err() != nil {
			return errors.Join(sendErr, ctx.Err())
		}
		if err := s.sendReviewNotification(ctx, now, notifiedOn, notification, delivery); err != nil {
			sendErr = errors.Join(sendErr, fmt.Errorf("review notification for user %s: %w", notification.userID, err))
		}
	}
	return sendErr
}

func (s *Service) listDueReviewNotifications(ctx context.Context, now time.Time, notifiedOn string) (notifications []reviewNotification, err error) {
	const query = `
		SELECT record.user_id, count(*)
		FROM learning_records AS record
		CROSS JOIN LATERAL (` + nextReviewStage + `) AS next
		WHERE record.created_at <= $1 AND ` + reviewDueAt + ` <= $2
		  AND record.review_ended_at IS NULL
		  AND NOT EXISTS (
			SELECT 1 FROM review_notification_days AS day
			WHERE day.user_id = record.user_id AND day.notified_on = $3::text::date
		  )
		  AND EXISTS (
			SELECT 1 FROM review_notification_emails AS email
			WHERE email.user_id = record.user_id
			  AND email.verified_email IS NOT NULL AND email.unsubscribed_at IS NULL
		  )
		GROUP BY record.user_id
		ORDER BY record.user_id
	`
	rows, err := s.db.QueryContext(ctx, query, now.Add(-firstReviewDelay), now, notifiedOn)
	if err != nil {
		return nil, fmt.Errorf("select due review notifications: %w", err)
	}
	defer func() { err = closeRows(rows, err) }()

	for rows.Next() {
		var notification reviewNotification
		if err := rows.Scan(&notification.userID, &notification.dueCount); err != nil {
			return nil, fmt.Errorf("scan review notification: %w", err)
		}
		notifications = append(notifications, notification)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read review notifications: %w", err)
	}
	return notifications, nil
}

func (s *Service) sendReviewNotification(ctx context.Context, now time.Time, notifiedOn string, notification reviewNotification, delivery ReviewNotificationDelivery) (err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin review notification: %w", err)
	}
	defer func() { err = finishTx(tx, err) }()

	var userID string
	err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE id = $1 FOR UPDATE", notification.userID).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock review notification user: %w", err)
	}

	// A separate query sees any day committed while this transaction waited for the user lock.
	var recorded bool
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM review_notification_days WHERE user_id = $1 AND notified_on = $2::text::date
		)
	`, userID, notifiedOn).Scan(&recorded)
	if err != nil {
		return fmt.Errorf("check review notification day: %w", err)
	}
	if recorded {
		return nil
	}

	// Lock users before emails, as unsubscribe does. This read sees stops,
	// address changes, and verified address removals committed since selection.
	var verifiedEmail sql.NullString
	var unsubscribedAt sql.NullTime
	err = tx.QueryRowContext(ctx, `
		SELECT verified_email, unsubscribed_at
		FROM review_notification_emails WHERE user_id = $1 FOR UPDATE
	`, userID).Scan(&verifiedEmail, &unsubscribedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check review notification subscription: %w", err)
	}
	if !verifiedEmail.Valid || unsubscribedAt.Valid {
		return nil
	}

	if err := delivery.Sender.Send(ctx, ReviewMail{
		To:      verifiedEmail.String,
		Subject: "復習のお知らせ",
		Body:    fmt.Sprintf("期限到来の復習: %d件\r\n%s\r\n", notification.dueCount, delivery.AppURL),
	}); err != nil {
		return fmt.Errorf("send review email: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO review_notification_days (user_id, notified_on, due_count, logged_at)
		VALUES ($1, $2::text::date, $3, $4)
		ON CONFLICT (user_id, notified_on) DO NOTHING
	`, userID, notifiedOn, notification.dueCount, now)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		delivery.Logf("review email sent but recording failed, may resend on the same day: user_id=%s day=%s error=%v", userID, notifiedOn, err)
		return fmt.Errorf("record sent review email: %w", err)
	}
	return nil
}
