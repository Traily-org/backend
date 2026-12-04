UPDATE users
SET email = $2,
    password = COALESCE(NULLIF($3, ''), password),
    name = $4,
    username = $5,
    display_name = $6,
    avatar_url = $7,
    updated_at = now()
WHERE id = $1
RETURNING id, email, password, name, username, display_name, avatar_url, role, total_points, banner_color, banner_pattern, avatar_icon, featured_stats, profile_sections, created_at, updated_at;
