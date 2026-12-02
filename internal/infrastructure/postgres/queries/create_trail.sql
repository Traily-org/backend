INSERT INTO trails (user_id, name, description, difficulty, distance_meters, elevation_gain_meters, elevation_loss_meters, estimated_duration_seconds, path, is_published, location, cover_photo_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, ST_GeomFromText($9, 4326), $10, $11, $12)
RETURNING id::text;
