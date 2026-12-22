-- User deletion cascades to connection_tokens. These two keys were NO ACTION,
-- so a user with reconnection history could not be deleted.
ALTER TABLE connection_reconnections
    DROP CONSTRAINT connection_reconnections_user_id_old_token_id_fkey,
    DROP CONSTRAINT connection_reconnections_user_id_new_token_id_fkey;

ALTER TABLE connection_reconnections
    ADD CONSTRAINT connection_reconnections_user_id_old_token_id_fkey
        FOREIGN KEY (user_id, old_token_id) REFERENCES connection_tokens (user_id, id) ON DELETE CASCADE,
    ADD CONSTRAINT connection_reconnections_user_id_new_token_id_fkey
        FOREIGN KEY (user_id, new_token_id) REFERENCES connection_tokens (user_id, id) ON DELETE CASCADE;
