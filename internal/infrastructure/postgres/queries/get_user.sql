SELECT id, email, password, name, username, display_name, avatar_url, role, total_points, banner_color, banner_pattern, avatar_icon, featured_stats, profile_sections, created_at, updated_at
FROM users
WHERE id = $1;
