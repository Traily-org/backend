-- What the trail sheet of the app shows beyond the route: the area or
-- village the trail is in, its cover photo, and the photo of each point of
-- interest. Photos are uploaded like any photo (presigned URL, then confirm)
-- and referenced here; deleting a photo only removes it from the trail.
ALTER TABLE trails
    ADD COLUMN location TEXT,
    ADD COLUMN cover_photo_id UUID
        REFERENCES photos(id)
        ON DELETE SET NULL;

ALTER TABLE waypoints
    ADD COLUMN photo_id UUID
        REFERENCES photos(id)
        ON DELETE SET NULL;

CREATE INDEX idx_waypoints_trail
    ON waypoints(trail_id, order_index);
