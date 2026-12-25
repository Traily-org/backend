-- The former schema needs a path: sessions without one cannot be kept.
DELETE FROM trail_sessions WHERE recorded_path IS NULL;

DROP INDEX idx_trail_sessions_user_started_at;
CREATE INDEX idx_trail_sessions_user
    ON trail_sessions(user_id);

ALTER TABLE trail_sessions
    ADD COLUMN is_private BOOLEAN NOT NULL DEFAULT false;

UPDATE trail_sessions SET is_private = (visibility <> 'public');

ALTER TABLE trail_sessions
    ALTER COLUMN recorded_path SET NOT NULL,
    ALTER COLUMN started_at DROP NOT NULL,
    DROP COLUMN moving_time_seconds,
    DROP COLUMN note,
    DROP COLUMN visibility;
