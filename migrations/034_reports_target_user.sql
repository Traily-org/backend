-- Store the user concerned by a report (the reported user, or the author of
-- the reported content) so moderation keeps the link even if the content is
-- later deleted, and can query all reports against a given user.
ALTER TABLE reports
    ADD COLUMN target_user_id UUID
        REFERENCES users(id)
        ON DELETE SET NULL;

-- Backfill existing reports from their current targets.
UPDATE reports r
SET target_user_id = CASE r.target_type
    WHEN 'user' THEN (SELECT u.id FROM users u WHERE u.id = r.target_id)
    WHEN 'photo' THEN (SELECT p.user_id FROM photos p WHERE p.id = r.target_id)
    WHEN 'observation' THEN (SELECT o.user_id FROM observations o WHERE o.id = r.target_id)
    WHEN 'trail' THEN (SELECT t.user_id FROM trails t WHERE t.id = r.target_id)
END
WHERE r.target_user_id IS NULL;

CREATE INDEX idx_reports_target_user
    ON reports(target_user_id);
