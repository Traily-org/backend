package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/trail"
	"github.com/traily-org/server/internal/pkg/apperror"
)

// TrailRepository is the PostgreSQL implementation of trail.Repository.
type TrailRepository struct {
	pool *pgxpool.Pool
}

// NewTrailRepository returns a TrailRepository backed by the given pool.
func NewTrailRepository(pool *pgxpool.Pool) *TrailRepository {
	return &TrailRepository{pool: pool}
}

// GetByID returns the trail identified by id, or trail.ErrNotFound.
func (r *TrailRepository) GetByID(ctx context.Context, id string) (trail.Trail, error) {
	t, err := scanTrail(r.pool.QueryRow(ctx, getTrailQuery, id))
	if err != nil {
		return trail.Trail{}, mapError(err, trail.ErrNotFound)
	}

	return t, nil
}

// ListByUserID returns the trails owned by userID, most recent first.
// Unpublished trails are left out unless includeUnpublished is set.
func (r *TrailRepository) ListByUserID(ctx context.Context, userID string, includeUnpublished bool) ([]trail.Trail, error) {
	rows, err := r.pool.Query(ctx, listTrailsByUserQuery, userID, includeUnpublished)
	if err != nil {
		return nil, mapError(err, trail.ErrNotFound)
	}
	defer rows.Close()

	trails := []trail.Trail{}
	for rows.Next() {
		t, err := scanTrail(rows)
		if err != nil {
			return nil, mapError(err, trail.ErrNotFound)
		}
		trails = append(trails, t)
	}
	if err := rows.Err(); err != nil {
		return nil, mapError(err, trail.ErrNotFound)
	}

	return trails, nil
}

// Create inserts t and returns the stored trail. A user_id that does not
// reference an existing user is reported as a validation error.
func (r *TrailRepository) Create(ctx context.Context, t trail.Trail) (trail.Trail, error) {
	var coverID *string
	if t.Cover != nil {
		coverID = &t.Cover.ID
	}
	var id string
	err := r.pool.QueryRow(ctx, createTrailQuery,
		t.UserID,
		t.Name,
		t.Description,
		string(t.Difficulty),
		t.DistanceMeters,
		t.ElevationGainMeters,
		t.ElevationLossMeters,
		t.EstimatedDurationSeconds,
		lineStringWKT(t.Path),
		t.IsPublished,
		t.Location,
		coverID,
	).Scan(&id)
	if err != nil {
		return trail.Trail{}, mapError(err, trail.ErrNotFound)
	}

	return r.GetByID(ctx, id)
}

const (
	photoUsableQuery = `SELECT EXISTS (SELECT 1 FROM photos WHERE id = $1 AND user_id = $2 AND confirmed_at IS NOT NULL)`

	waypointColumns = `w.id::text, w.trail_id::text, w.label, w.description, ST_X(w.location), ST_Y(w.location),
		w.order_index, p.id::text, p.storage_key, w.created_at`

	listWaypointsQuery = `
		SELECT ` + waypointColumns + `
		FROM waypoints w LEFT JOIN photos p ON p.id = w.photo_id
		WHERE w.trail_id = $1
		ORDER BY w.order_index`

	// addWaypointQuery appends the point after the last one of the trail.
	// The unique (trail_id, order_index) constraint makes a concurrent
	// append fail rather than share a position.
	addWaypointQuery = `
		WITH added AS (
			INSERT INTO waypoints (trail_id, label, description, location, photo_id, order_index)
			VALUES ($1, $2, $3, ST_SetSRID(ST_MakePoint($4, $5), 4326), $6,
				(SELECT COALESCE(max(order_index) + 1, 0) FROM waypoints WHERE trail_id = $1))
			RETURNING *
		)
		SELECT ` + waypointColumns + `
		FROM added w LEFT JOIN photos p ON p.id = w.photo_id`
)

// PhotoUsable reports whether photoID is a confirmed photo of userID.
func (r *TrailRepository) PhotoUsable(ctx context.Context, photoID, userID string) (bool, error) {
	var usable bool
	if err := r.pool.QueryRow(ctx, photoUsableQuery, photoID, userID).Scan(&usable); err != nil {
		return false, mapError(err, trail.ErrPhotoNotUsable)
	}
	return usable, nil
}

// ListWaypoints returns the points of interest of the trail, in order.
func (r *TrailRepository) ListWaypoints(ctx context.Context, trailID string) ([]trail.Waypoint, error) {
	rows, err := r.pool.Query(ctx, listWaypointsQuery, trailID)
	if err != nil {
		return nil, mapError(err, trail.ErrNotFound)
	}
	defer rows.Close()

	waypoints := []trail.Waypoint{}
	for rows.Next() {
		w, err := scanWaypoint(rows)
		if err != nil {
			return nil, mapError(err, trail.ErrNotFound)
		}
		waypoints = append(waypoints, w)
	}
	if err := rows.Err(); err != nil {
		return nil, mapError(err, trail.ErrNotFound)
	}
	return waypoints, nil
}

// AddWaypoint appends a point of interest to the trail and returns it.
func (r *TrailRepository) AddWaypoint(ctx context.Context, trailID string, in trail.WaypointInput) (trail.Waypoint, error) {
	w, err := scanWaypoint(r.pool.QueryRow(ctx, addWaypointQuery,
		trailID, in.Label, in.Description, in.Location.Longitude, in.Location.Latitude, in.PhotoID))
	if err != nil {
		return trail.Waypoint{}, mapError(err, trail.ErrNotFound)
	}
	return w, nil
}

func scanWaypoint(row pgx.Row) (trail.Waypoint, error) {
	var (
		w                 trail.Waypoint
		photoID, photoKey *string
	)
	err := row.Scan(&w.ID, &w.TrailID, &w.Label, &w.Description, &w.Location.Longitude, &w.Location.Latitude,
		&w.Order, &photoID, &photoKey, &w.CreatedAt)
	if err != nil {
		return trail.Waypoint{}, err
	}
	if photoID != nil {
		w.Photo = &trail.Photo{ID: *photoID, StorageKey: *photoKey}
	}
	return w, nil
}

func scanTrail(row pgx.Row) (trail.Trail, error) {
	var (
		t                   trail.Trail
		difficulty          string
		geoJSON             string
		coverID, coverKey   *string
		creatorName, avatar *string
	)
	err := row.Scan(
		&t.ID,
		&t.UserID,
		&t.Name,
		&t.Description,
		&difficulty,
		&t.DistanceMeters,
		&t.ElevationGainMeters,
		&t.ElevationLossMeters,
		&t.EstimatedDurationSeconds,
		&geoJSON,
		&t.IsOfficial,
		&t.IsPublished,
		&t.CreatedAt,
		&t.UpdatedAt,
		&t.Location,
		&coverID,
		&coverKey,
		&creatorName,
		&avatar,
	)
	if err != nil {
		return trail.Trail{}, err
	}

	if coverID != nil {
		t.Cover = &trail.Photo{ID: *coverID, StorageKey: *coverKey}
	}
	if t.UserID != nil {
		t.Creator = &trail.Creator{ID: *t.UserID, DisplayName: creatorName, AvatarURL: avatar}
	}

	t.Difficulty = trail.Difficulty(difficulty)
	t.Path, err = pathFromGeoJSON(geoJSON)
	if err != nil {
		return trail.Trail{}, apperror.Internal(err)
	}

	return t, nil
}

// lineStringWKT renders path as a WKT LINESTRING ("lon lat" pairs).
func lineStringWKT(path []trail.Coordinate) string {
	points := make([]string, len(path))
	for i, c := range path {
		points[i] = strconv.FormatFloat(c.Longitude, 'f', -1, 64) + " " + strconv.FormatFloat(c.Latitude, 'f', -1, 64)
	}

	return "LINESTRING(" + strings.Join(points, ", ") + ")"
}

// pathFromGeoJSON parses the GeoJSON LineString produced by ST_AsGeoJSON.
func pathFromGeoJSON(geoJSON string) ([]trail.Coordinate, error) {
	var line struct {
		Type        string      `json:"type"`
		Coordinates [][]float64 `json:"coordinates"`
	}
	if err := json.Unmarshal([]byte(geoJSON), &line); err != nil {
		return nil, fmt.Errorf("parse trail path: %w", err)
	}
	if line.Type != "LineString" {
		return nil, fmt.Errorf("parse trail path: unexpected geometry type %q", line.Type)
	}

	path := make([]trail.Coordinate, len(line.Coordinates))
	for i, c := range line.Coordinates {
		if len(c) < 2 {
			return nil, fmt.Errorf("parse trail path: point %d has %d values", i, len(c))
		}
		path[i] = trail.Coordinate{Longitude: c[0], Latitude: c[1]}
	}

	return path, nil
}
