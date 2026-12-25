-- A session is created when the hike starts, before there is anything to
-- draw, then completed when it ends (TRA-93). No code wrote this table yet.
UPDATE trail_sessions SET started_at = COALESCE(ended_at, created_at) WHERE started_at IS NULL;

ALTER TABLE trail_sessions
    ALTER COLUMN recorded_path DROP NOT NULL,
    ALTER COLUMN started_at SET NOT NULL,
    ADD COLUMN moving_time_seconds INTEGER
        CONSTRAINT trail_sessions_moving_time_positive CHECK (moving_time_seconds >= 0),
    ADD COLUMN note TEXT,
    -- Private by default, unlike observations: a track can give away where
    -- someone lives.
    ADD COLUMN visibility visibility_level NOT NULL DEFAULT 'private';

UPDATE trail_sessions SET visibility = 'public' WHERE NOT is_private;

ALTER TABLE trail_sessions DROP COLUMN is_private;

-- The history of a hiker, most recent first. Covers the lookups by user.
DROP INDEX idx_trail_sessions_user;
CREATE INDEX idx_trail_sessions_user_started_at
    ON trail_sessions(user_id, started_at DESC);
