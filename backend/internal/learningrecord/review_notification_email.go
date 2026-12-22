package learningrecord

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kushima-takeshi/code-learning-companion/backend/internal/auth"
)

const notificationEmailLifetime = 24 * time.Hour
const notificationEmailConfirmPath = "/web/notification-email/confirm"

var (
	errNotificationEmailUnconfigured = errors.New("notification email is not configured")
	errNotificationEmailSend         = errors.New("notification email could not be sent")
	errNotificationEmailNotVerified  = errors.New("notification email is not verified")
)

type NotificationEmailDelivery struct {
	Sender       ReviewMailSender
	APIPublicURL string
}

type notificationEmailState struct {
	VerifiedEmail    *string    `json:"verified_email,omitempty"`
	VerifiedAt       *time.Time `json:"verified_at,omitempty"`
	ConsentedAt      *time.Time `json:"consented_at,omitempty"`
	PendingEmail     *string    `json:"pending_email,omitempty"`
	PendingExpiresAt *time.Time `json:"pending_expires_at,omitempty"`
	UnsubscribedAt   *time.Time `json:"unsubscribed_at,omitempty"`
}

const notificationEmailStateColumns = "verified_email, verified_at, consented_at, pending_email, pending_expires_at, unsubscribed_at"

func scanNotificationEmailState(row *sql.Row) (notificationEmailState, error) {
	var state notificationEmailState
	err := row.Scan(&state.VerifiedEmail, &state.VerifiedAt, &state.ConsentedAt, &state.PendingEmail, &state.PendingExpiresAt, &state.UnsubscribedAt)
	return state, err
}

func (s *Service) getNotificationEmail(ctx context.Context, userID string) (notificationEmailState, error) {
	state, err := scanNotificationEmailState(s.db.QueryRowContext(ctx, `
		SELECT `+notificationEmailStateColumns+` FROM review_notification_emails WHERE user_id = $1
	`, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return notificationEmailState{}, nil
	}
	return state, err
}

func (s *Service) setNotificationEmailUnsubscribed(ctx context.Context, userID string, unsubscribed bool) (state notificationEmailState, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return notificationEmailState{}, err
	}
	defer func() { err = finishTx(tx, err) }()

	// Share the daily sender's user lock before locking the email row.
	// Registration and confirmation don't acquire a user lock after locking the email row.
	var lockedUserID string
	err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE id = $1 FOR UPDATE", userID).Scan(&lockedUserID)
	if errors.Is(err, sql.ErrNoRows) {
		return notificationEmailState{}, errNotificationEmailNotVerified
	}
	if err != nil {
		return notificationEmailState{}, err
	}

	state, err = scanNotificationEmailState(tx.QueryRowContext(ctx, `
		SELECT `+notificationEmailStateColumns+` FROM review_notification_emails WHERE user_id = $1 FOR UPDATE
	`, lockedUserID))
	if errors.Is(err, sql.ErrNoRows) {
		return notificationEmailState{}, errNotificationEmailNotVerified
	}
	if err != nil {
		return notificationEmailState{}, err
	}
	if state.VerifiedEmail == nil {
		return notificationEmailState{}, errNotificationEmailNotVerified
	}
	if (state.UnsubscribedAt != nil) == unsubscribed {
		return state, nil
	}

	now := s.now().UTC()
	var unsubscribedAt *time.Time
	if unsubscribed {
		unsubscribedAt = &now
	}
	state, err = scanNotificationEmailState(tx.QueryRowContext(ctx, `
		UPDATE review_notification_emails
		SET unsubscribed_at = $2, updated_at = $3
		WHERE user_id = $1
		RETURNING `+notificationEmailStateColumns, lockedUserID, unsubscribedAt, now))
	if err != nil {
		return notificationEmailState{}, err
	}
	if err := tx.Commit(); err != nil {
		return notificationEmailState{}, err
	}
	return state, nil
}

func (s *Service) registerNotificationEmail(ctx context.Context, userID, email string, delivery NotificationEmailDelivery) (state notificationEmailState, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return notificationEmailState{}, err
	}
	defer func() { err = finishTx(tx, err) }()

	// Create a lock target even for the first registration. An unsuccessful send rolls this back too.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO review_notification_emails (user_id, updated_at)
		VALUES ($1, now()) ON CONFLICT (user_id) DO NOTHING
	`, userID)
	if err != nil {
		return notificationEmailState{}, err
	}
	state, err = scanNotificationEmailState(tx.QueryRowContext(ctx, `
		SELECT `+notificationEmailStateColumns+` FROM review_notification_emails WHERE user_id = $1 FOR UPDATE
	`, userID))
	if err != nil {
		return notificationEmailState{}, err
	}
	if state.VerifiedEmail != nil && *state.VerifiedEmail == email {
		if state.PendingEmail == nil {
			return state, nil
		}
		state, err = scanNotificationEmailState(tx.QueryRowContext(ctx, `
			UPDATE review_notification_emails
			SET pending_email = NULL, pending_token_hash = NULL, pending_expires_at = NULL,
			    pending_consented_at = NULL, updated_at = $2
			WHERE user_id = $1
			RETURNING `+notificationEmailStateColumns, userID, s.now().UTC()))
		if err != nil {
			return notificationEmailState{}, err
		}
		if err := tx.Commit(); err != nil {
			return notificationEmailState{}, err
		}
		return state, nil
	}
	if delivery.Sender == nil {
		return notificationEmailState{}, errNotificationEmailUnconfigured
	}

	token, hash, err := auth.NewSessionToken()
	if err != nil {
		return notificationEmailState{}, err
	}
	registeredAt := s.now().UTC().Truncate(time.Microsecond)
	expiresAt := registeredAt.Add(notificationEmailLifetime)
	state, err = scanNotificationEmailState(tx.QueryRowContext(ctx, `
		UPDATE review_notification_emails
		SET pending_email = $2, pending_token_hash = $3, pending_expires_at = $4,
		    pending_consented_at = $5, updated_at = $5
		WHERE user_id = $1
		RETURNING `+notificationEmailStateColumns, userID, email, hash, expiresAt, registeredAt))
	if err != nil {
		return notificationEmailState{}, err
	}

	link := strings.TrimRight(delivery.APIPublicURL, "/") + notificationEmailConfirmPath + "?token=" + token
	if err := delivery.Sender.Send(ctx, ReviewMail{
		To:      email,
		Subject: "復習通知メールの宛先確認",
		Body:    fmt.Sprintf("復習通知を受け取るメールアドレスを確認してください。\r\n%s\r\nこのリンクは24時間で期限切れになります。\r\n", link),
	}); err != nil {
		return notificationEmailState{}, errNotificationEmailSend
	}

	if err := tx.Commit(); err != nil {
		return notificationEmailState{}, err
	}
	return state, nil
}

func (s *Service) confirmNotificationEmail(ctx context.Context, token string) (ok bool, err error) {
	if len(token) != 64 {
		return false, nil
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer func() { err = finishTx(tx, err) }()

	var userID string
	var expiresAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT user_id, pending_expires_at
		FROM review_notification_emails WHERE pending_token_hash = $1 FOR UPDATE
	`, auth.HashToken(token)).Scan(&userID, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := s.now().UTC()
	if !now.Before(expiresAt) {
		return false, nil
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE review_notification_emails
		SET verified_email = pending_email, verified_at = $2, consented_at = pending_consented_at,
		    pending_email = NULL, pending_token_hash = NULL, pending_expires_at = NULL,
		    pending_consented_at = NULL, updated_at = $2
		WHERE user_id = $1
	`, userID, now)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
