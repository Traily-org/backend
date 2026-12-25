package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/trail"
	"github.com/traily-org/server/internal/domain/trailsession"
)

const (
	trailSessionColumns = `id::text, user_id::text, trail_id::text, started_at, ended_at,
		distance_m, moving_time_seconds, elevation_gain_m, elevation_loss_m,
		note, visibility::text, created_at, updated_at`

	// saveTrailSessionQuery returns no row when the session exists and must
	// not change: it is someone else's, already finished, or started twice.
	saveTrailSessionQuery = `
		INSERT INTO trail_sessions (id, user_id, trail_id, started_at, ended_at, distance_m,
			moving_time_seconds, elevation_gain_m, elevation_loss_m, recorded_path, note, visibility)
		VALUES ($1, $2,
			(SELECT t.id FROM trails t WHERE t.id = $3 AND (t.is_published OR t.user_id = $2)),
			$4, $5, $6, $7, $8, $9, ST_GeomFromText($10, 4326), $11,
			COALESCE($12::text::visibility_level, 'private'))
		ON CONFLICT (id) DO UPDATE SET
			trail_id = COALESCE(EXCLUDED.trail_id, trail_sessions.trail_id),
			started_at = EXCLUDED.started_at,
			ended_at = EXCLUDED.ended_at,
			distance_m = EXCLUDED.distance_m,
			moving_time_seconds = EXCLUDED.moving_time_seconds,
			elevation_gain_m = EXCLUDED.elevation_gain_m,
			elevation_loss_m = EXCLUDED.elevation_loss_m,
			recorded_path = EXCLUDED.recorded_path,
			note = COALESCE(EXCLUDED.note, trail_sessions.note),
			visibility = COALESCE($12::text::visibility_level, trail_sessions.visibility),
			updated_at = now()
		WHERE trail_sessions.user_id = EXCLUDED.user_id
			AND trail_sessions.ended_at IS NULL
			AND EXCLUDED.ended_at IS NOT NULL
		RETURNING ` + trailSessionColumns + `, NULL::text, xmax = 0`

	getTrailSessionQuery = `SELECT ` + trailSessionColumns + `, ST_AsGeoJSON(recorded_path, 15)
		FROM trail_sessions WHERE id = $1`

	// Lists and writes leave the path out: it can weigh several megabytes.
	getTrailSessionSummaryQuery = `SELECT ` + trailSessionColumns + `, NULL::text
		FROM trail_sessions WHERE id = $1`

	listTrailSessionsQuery = `SELECT ` + trailSessionColumns + `, NULL::text
		FROM trail_sessions WHERE user_id = $1
		ORDER BY started_at DESC, id
		LIMIT $2 OFFSET $3`

	countTrailSessionsQuery = `SELECT count(*) FROM trail_sessions WHERE user_id = $1`

	updateTrailSessionQuery = `
		UPDATE trail_sessions SET
			note = CASE WHEN $2::text IS NULL THEN note ELSE NULLIF($2::text, '') END,
			visibility = COALESCE($3::text::visibility_level, visibility),
			updated_at = now()
		WHERE id = $1
		RETURNING ` + trailSessionColumns + `, NULL::text`

	deleteTrailSessionQuery = `DELETE FROM trail_sessions WHERE id = $1`
)

// TrailSessionRepository is the PostgreSQL implementation of
// trailsession.Repository.
type TrailSessionRepository struct {
	pool *pgxpool.Pool
}

// NewTrailSessionRepository returns a TrailSessionRepository backed by the
// given pool.
func NewTrailSessionRepository(pool *pgxpool.Pool) *TrailSessionRepository {
	return &TrailSessionRepository{pool: pool}
}

// Save creates or completes the session r.ID in a single statement, so that
// two sendings arriving together cannot create it twice.
func (r *TrailSessionRepository) Save(ctx context.Context, rec trailsession.Recording) (trailsession.Session, bool, error) {
	var path, visibility *string
	if rec.Path != nil {
		wkt := lineStringWKT(rec.Path)
		path = &wkt
	}
	if rec.Visibility != "" {
		v := string(rec.Visibility)
		visibility = &v
	}

	var created bool
	s, err := scanTrailSession(r.pool.QueryRow(ctx, saveTrailSessionQuery,
		rec.ID, rec.UserID, rec.TrailID, rec.StartedAt, rec.EndedAt, rec.DistanceMeters,
		rec.MovingTimeSeconds, rec.ElevationGainMeters, rec.ElevationLossMeters,
		path, rec.Note, visibility,
	), &created)
	if err == nil {
		return s, created, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return trailsession.Session{}, false, mapError(err, trailsession.ErrNotFound)
	}

	s, err = scanTrailSession(r.pool.QueryRow(ctx, getTrailSessionSummaryQuery, rec.ID))
	if err != nil {
		return trailsession.Session{}, false, mapError(err, trailsession.ErrNotFound)
	}
	if s.UserID != rec.UserID {
		return trailsession.Session{}, false, trailsession.ErrIDTaken
	}
	return s, false, nil
}

// GetByID returns the session identified by id with its path, or
// trailsession.ErrNotFound.
func (r *TrailSessionRepository) GetByID(ctx context.Context, id string) (trailsession.Session, error) {
	s, err := scanTrailSession(r.pool.QueryRow(ctx, getTrailSessionQuery, id))
	if err != nil {
		return trailsession.Session{}, mapError(err, trailsession.ErrNotFound)
	}
	return s, nil
}

// ListByUser returns the sessions of userID, most recently started first,
// with their total number.
func (r *TrailSessionRepository) ListByUser(ctx context.Context, userID string, limit, offset int) (trailsession.Page, error) {
	var total int
	if err := r.pool.QueryRow(ctx, countTrailSessionsQuery, userID).Scan(&total); err != nil {
		return trailsession.Page{}, mapError(err, trailsession.ErrNotFound)
	}

	rows, err := r.pool.Query(ctx, listTrailSessionsQuery, userID, limit, offset)
	if err != nil {
		return trailsession.Page{}, mapError(err, trailsession.ErrNotFound)
	}
	defer rows.Close()

	items := []trailsession.Session{}
	for rows.Next() {
		s, err := scanTrailSession(rows)
		if err != nil {
			return trailsession.Page{}, mapError(err, trailsession.ErrNotFound)
		}
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return trailsession.Page{}, mapError(err, trailsession.ErrNotFound)
	}
	return trailsession.Page{Items: items, Total: total, Limit: limit, Offset: offset}, nil
}

// Update changes the note and the visibility, each when not nil, and returns
// the session. An empty note removes it.
func (r *TrailSessionRepository) Update(ctx context.Context, id string, changes trailsession.Changes) (trailsession.Session, error) {
	var visibility *string
	if changes.Visibility != nil {
		v := string(*changes.Visibility)
		visibility = &v
	}
	s, err := scanTrailSession(r.pool.QueryRow(ctx, updateTrailSessionQuery, id, changes.Note, visibility))
	if err != nil {
		return trailsession.Session{}, mapError(err, trailsession.ErrNotFound)
	}
	return s, nil
}

// Delete removes the session id; the database detaches its observations.
func (r *TrailSessionRepository) Delete(ctx context.Context, id string) error {
	if _, err := r.pool.Exec(ctx, deleteTrailSessionQuery, id); err != nil {
		return mapError(err, trailsession.ErrNotFound)
	}
	return nil
}

// scanTrailSession reads trailSessionColumns and the path, then extra.
func scanTrailSession(row pgx.Row, extra ...any) (trailsession.Session, error) {
	var (
		s          trailsession.Session
		visibility string
		path       *string
	)
	dest := []any{
		&s.ID, &s.UserID, &s.TrailID, &s.StartedAt, &s.EndedAt,
		&s.DistanceMeters, &s.MovingTimeSeconds, &s.ElevationGainMeters, &s.ElevationLossMeters,
		&s.Note, &visibility, &s.CreatedAt, &s.UpdatedAt, &path,
	}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		return trailsession.Session{}, err
	}
	s.Visibility = observation.Visibility(visibility)
	if path != nil {
		var (
			coordinates []trail.Coordinate
			err         error
		)
		if coordinates, err = pathFromGeoJSON(*path); err != nil {
			return trailsession.Session{}, err
		}
		s.Path = coordinates
	}
	return s, nil
}
