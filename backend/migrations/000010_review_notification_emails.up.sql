CREATE TABLE review_notification_emails (
    user_id UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    verified_email TEXT,
    verified_at TIMESTAMPTZ,
    consented_at TIMESTAMPTZ,
    pending_email TEXT,
    pending_token_hash BYTEA CHECK (octet_length(pending_token_hash) = 32),
    pending_expires_at TIMESTAMPTZ,
    pending_consented_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL,
    CHECK (num_nonnulls(verified_email, verified_at, consented_at) IN (0, 3)),
    CHECK (num_nonnulls(pending_email, pending_token_hash, pending_expires_at, pending_consented_at) IN (0, 4))
);

CREATE UNIQUE INDEX review_notification_emails_pending_token_hash_idx
    ON review_notification_emails (pending_token_hash)
    WHERE pending_token_hash IS NOT NULL;
