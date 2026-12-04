INSERT INTO users (email, password, name, username, display_name, avatar_url)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, email, password, name, username, display_name, avatar_url, role, total_points, banner_color, banner_pattern, avatar_icon, featured_stats, profile_sections, created_at, updated_at;
