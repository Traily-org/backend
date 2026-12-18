DROP INDEX idx_reports_target_user;

ALTER TABLE reports
    DROP COLUMN target_user_id;
