DROP INDEX idx_waypoints_trail;

ALTER TABLE waypoints
    DROP COLUMN photo_id;

ALTER TABLE trails
    DROP COLUMN location,
    DROP COLUMN cover_photo_id;
