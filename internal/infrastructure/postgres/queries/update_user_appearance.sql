UPDATE users
SET banner_color = $2,
    banner_pattern = $3,
    avatar_icon = $4,
    featured_stats = $5,
    profile_sections = $6,
    updated_at = now()
WHERE id = $1
RETURNING id, email, password, name, username, display_name, avatar_url, role, total_points, banner_color, banner_pattern, avatar_icon, featured_stats, profile_sections, created_at, updated_at;
