package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/species"
)

// uniqueObservationPhotoIndex allows one observation per photo.
const uniqueObservationPhotoIndex = "uq_observations_photo"

const (
	observationColumns = `o.id::text, o.user_id::text,
		s.id::text, s.scientific_name, s.common_name, s.category::text,
		o.photo_id::text, o.trail_id::text, o.trail_session_id::text,
		ST_X(o.location), ST_Y(o.location), o.altitude_meters, o.confidence_score,
		o.validation_status::text, o.visibility::text, o.observed_at, o.created_at, o.updated_at`

	observationFrom = `FROM observations o LEFT JOIN species s ON s.id = o.species_id`

	getObservationQuery = `SELECT ` + observationColumns + ` ` + observationFrom + ` WHERE o.id = $1`

	createObservationQuery = `
		INSERT INTO observations (user_id, species_id, photo_id, trail_id, location, altitude_meters,
			confidence_score, visibility, observed_at, trail_session_id)
		VALUES ($1, $2, $3, $4, ST_SetSRID(ST_MakePoint($5, $6), 4326), $7, $8, $9::text::visibility_level, $10, $11)
		RETURNING id::text`

	// observationFilter keeps the observations of $1 whose species is of
	// category $2, or all of them when $2 is null.
	observationFilter = `o.user_id = $1 AND ($2::text IS NULL OR s.category = $2::text::species_category)`

	listObservationsQuery = `
		SELECT ` + observationColumns + ` ` + observationFrom + `
		WHERE ` + observationFilter + `
		ORDER BY o.observed_at DESC, o.id
		LIMIT $3 OFFSET $4`

	countObservationsQuery = `SELECT count(*) ` + observationFrom + ` WHERE ` + observationFilter

	updateObservationQuery = `
		UPDATE observations SET
			species_id = COALESCE($2, species_id),
			validation_status = CASE WHEN species_id IS DISTINCT FROM COALESCE($2::uuid, species_id) THEN 'pending' ELSE validation_status END,
			visibility = COALESCE($3::text::visibility_level, visibility),
			updated_at = now()
		WHERE id = $1`

	deleteObservationQuery = `DELETE FROM observations WHERE id = $1`

	photoOwnerQuery = `SELECT user_id::text, confirmed_at IS NOT NULL FROM photos WHERE id = $1`

	speciesByIDQuery   = `SELECT id::text FROM species WHERE id = $1`
	speciesByNameQuery = `SELECT id::text FROM species WHERE lower(scientific_name) = lower($1)`

	trailVisibleQuery = `SELECT EXISTS (SELECT 1 FROM trails WHERE id = $1 AND (is_published OR user_id = $2))`

	ownsTrailSessionQuery = `SELECT EXISTS (SELECT 1 FROM trail_sessions WHERE id = $1 AND user_id = $2)`
)

// ObservationRepository is the PostgreSQL implementation of
// observation.Repository.
type ObservationRepository struct {
	pool *pgxpool.Pool
}

// NewObservationRepository returns an ObservationRepository backed by the
// given pool.
func NewObservationRepository(pool *pgxpool.Pool) *ObservationRepository {
	return &ObservationRepository{pool: pool}
}

// PhotoOwner returns the owner of the photo and whether its upload is
// confirmed, or observation.ErrPhotoNotFound.
func (r *ObservationRepository) PhotoOwner(ctx context.Context, photoID string) (string, bool, error) {
	var (
		owner     string
		confirmed bool
	)
	if err := r.pool.QueryRow(ctx, photoOwnerQuery, photoID).Scan(&owner, &confirmed); err != nil {
		return "", false, mapError(err, observation.ErrPhotoNotFound)
	}
	return owner, confirmed, nil
}

// ResolveSpecies returns the ID of the species ref designates, matching the
// scientific name without case, or observation.ErrSpeciesNotFound.
func (r *ObservationRepository) ResolveSpecies(ctx context.Context, ref observation.SpeciesRef) (string, error) {
	query, arg := speciesByIDQuery, ref.ID
	if ref.ID == "" {
		query, arg = speciesByNameQuery, ref.ScientificName
	}
	var id string
	if err := r.pool.QueryRow(ctx, query, arg).Scan(&id); err != nil {
		return "", mapError(err, observation.ErrSpeciesNotFound)
	}
	return id, nil
}

// TrailVisible reports whether the trail exists and is published or owned by
// userID.
func (r *ObservationRepository) TrailVisible(ctx context.Context, trailID, userID string) (bool, error) {
	var visible bool
	if err := r.pool.QueryRow(ctx, trailVisibleQuery, trailID, userID).Scan(&visible); err != nil {
		return false, mapError(err, observation.ErrTrailNotFound)
	}
	return visible, nil
}

// OwnsTrailSession reports whether the trail session exists and belongs to
// userID.
func (r *ObservationRepository) OwnsTrailSession(ctx context.Context, sessionID, userID string) (bool, error) {
	var owned bool
	if err := r.pool.QueryRow(ctx, ownsTrailSessionQuery, sessionID, userID).Scan(&owned); err != nil {
		return false, mapError(err, observation.ErrTrailSessionNotFound)
	}
	return owned, nil
}

// Create stores o and returns it, or observation.ErrPhotoAlreadyObserved.
func (r *ObservationRepository) Create(ctx context.Context, o observation.NewObservation) (observation.Observation, error) {
	var id string
	err := r.pool.QueryRow(ctx, createObservationQuery,
		o.UserID, o.SpeciesID, o.PhotoID, o.TrailID,
		o.Location.Longitude, o.Location.Latitude, o.AltitudeMeters,
		o.Confidence, string(o.Visibility), o.ObservedAt, o.TrailSessionID,
	).Scan(&id)
	if isUniqueViolation(err, uniqueObservationPhotoIndex) {
		return observation.Observation{}, observation.ErrPhotoAlreadyObserved
	}
	if err != nil {
		return observation.Observation{}, mapError(err, observation.ErrNotFound)
	}
	return r.GetByID(ctx, id)
}

// GetByID returns the observation identified by id, or
// observation.ErrNotFound.
func (r *ObservationRepository) GetByID(ctx context.Context, id string) (observation.Observation, error) {
	o, err := scanObservation(r.pool.QueryRow(ctx, getObservationQuery, id))
	if err != nil {
		return observation.Observation{}, mapError(err, observation.ErrNotFound)
	}
	return o, nil
}

// ListByUser returns the observations of userID matching f, most recently
// observed first, with the total number of matches.
func (r *ObservationRepository) ListByUser(ctx context.Context, userID string, f observation.Filter) (observation.Page, error) {
	var category *string
	if f.Category != nil {
		c := string(*f.Category)
		category = &c
	}

	var total int
	if err := r.pool.QueryRow(ctx, countObservationsQuery, userID, category).Scan(&total); err != nil {
		return observation.Page{}, mapError(err, observation.ErrNotFound)
	}

	rows, err := r.pool.Query(ctx, listObservationsQuery, userID, category, f.Limit, f.Offset)
	if err != nil {
		return observation.Page{}, mapError(err, observation.ErrNotFound)
	}
	defer rows.Close()

	items := []observation.Observation{}
	for rows.Next() {
		o, err := scanObservation(rows)
		if err != nil {
			return observation.Page{}, mapError(err, observation.ErrNotFound)
		}
		items = append(items, o)
	}
	if err := rows.Err(); err != nil {
		return observation.Page{}, mapError(err, observation.ErrNotFound)
	}
	return observation.Page{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset}, nil
}

// Update sets the species, which puts the observation back to pending when it
// changes, and the visibility, each when not nil, then returns the observation.
func (r *ObservationRepository) Update(ctx context.Context, id string, speciesID *string, visibility *observation.Visibility) (observation.Observation, error) {
	var vis *string
	if visibility != nil {
		v := string(*visibility)
		vis = &v
	}
	tag, err := r.pool.Exec(ctx, updateObservationQuery, id, speciesID, vis)
	if err != nil {
		return observation.Observation{}, mapError(err, observation.ErrNotFound)
	}
	if tag.RowsAffected() == 0 {
		return observation.Observation{}, observation.ErrNotFound
	}
	return r.GetByID(ctx, id)
}

// Delete removes the observation id.
func (r *ObservationRepository) Delete(ctx context.Context, id string) error {
	if _, err := r.pool.Exec(ctx, deleteObservationQuery, id); err != nil {
		return mapError(err, observation.ErrNotFound)
	}
	return nil
}

func scanObservation(row pgx.Row) (observation.Observation, error) {
	var (
		o                                       observation.Observation
		speciesID, scientific, common, category *string
		status, visibility                      string
		observedAt, createdAt, updatedAt        time.Time
	)
	err := row.Scan(
		&o.ID, &o.UserID,
		&speciesID, &scientific, &common, &category,
		&o.PhotoID, &o.TrailID, &o.TrailSessionID,
		&o.Location.Longitude, &o.Location.Latitude, &o.AltitudeMeters, &o.Confidence,
		&status, &visibility, &observedAt, &createdAt, &updatedAt,
	)
	if err != nil {
		return observation.Observation{}, err
	}
	if speciesID != nil {
		o.Species = &observation.SpeciesSummary{
			ID:             *speciesID,
			ScientificName: *scientific,
			CommonName:     *common,
			Category:       species.Category(*category),
		}
	}
	o.ValidationStatus = observation.ValidationStatus(status)
	o.Visibility = observation.Visibility(visibility)
	o.ObservedAt, o.CreatedAt, o.UpdatedAt = observedAt, createdAt, updatedAt
	return o, nil
}
