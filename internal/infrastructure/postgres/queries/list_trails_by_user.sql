SELECT t.id, t.user_id, t.name, t.description, t.difficulty, t.distance_meters, t.elevation_gain_meters, t.elevation_loss_meters, t.estimated_duration_seconds, ST_AsGeoJSON(t.path), t.is_official, t.is_published, t.created_at, t.updated_at,
    t.location, p.id::text, p.storage_key, COALESCE(u.display_name, u.username), u.avatar_url
FROM trails t
LEFT JOIN photos p ON p.id = t.cover_photo_id
LEFT JOIN users u ON u.id = t.user_id
WHERE t.user_id = $1 AND (t.is_published OR $2)
ORDER BY t.created_at DESC, t.id;
