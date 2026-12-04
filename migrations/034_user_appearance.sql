-- Look of a profile, chosen by its owner (TRA-63): banner color and pattern,
-- avatar icon, the statistics put forward and the order of the sections.
-- The allowed values are checked by the user domain, so the app can offer
-- new ones without a migration.
ALTER TABLE users
    ADD COLUMN banner_color TEXT NOT NULL DEFAULT 'forest',
    ADD COLUMN banner_pattern TEXT NOT NULL DEFAULT 'mountains',
    ADD COLUMN avatar_icon TEXT,
    ADD COLUMN featured_stats TEXT[] NOT NULL
        DEFAULT ARRAY['hikes', 'distance', 'species']::TEXT[],
    ADD COLUMN profile_sections TEXT[] NOT NULL
        DEFAULT ARRAY['highlights', 'activity', 'species', 'recent_hikes', 'collections']::TEXT[];
