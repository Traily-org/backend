package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/photo"
)

const (
	photoColumns = `id::text, user_id::text, storage_key, taken_at, confirmed_at, created_at`

	createPhotoQuery = `
		INSERT INTO photos (id, user_id, storage_key, taken_at)
		VALUES ($1, $2, $3, $4)
		RETURNING ` + photoColumns

	getPhotoQuery = `
		SELECT ` + photoColumns + `
		FROM photos
		WHERE id = $1`

	confirmPhotoQuery = `
		UPDATE photos
		SET confirmed_at = $2
		WHERE id = $1
		RETURNING ` + photoColumns
)

// PhotoRepository is the PostgreSQL implementation of photo.Repository.
type PhotoRepository struct {
	pool *pgxpool.Pool
}

// NewPhotoRepository returns a PhotoRepository backed by the given pool.
func NewPhotoRepository(pool *pgxpool.Pool) *PhotoRepository {
	return &PhotoRepository{pool: pool}
}

// Create inserts p with its client-generated ID and returns the stored photo.
func (r *PhotoRepository) Create(ctx context.Context, p photo.Photo) (photo.Photo, error) {
	row := r.pool.QueryRow(ctx, createPhotoQuery, p.ID, p.UserID, p.StorageKey, p.TakenAt)
	created, err := scanPhoto(row)
	if err != nil {
		return photo.Photo{}, mapError(err, photo.ErrNotFound)
	}
	return created, nil
}

// GetByID returns the photo identified by id, or photo.ErrNotFound.
func (r *PhotoRepository) GetByID(ctx context.Context, id string) (photo.Photo, error) {
	p, err := scanPhoto(r.pool.QueryRow(ctx, getPhotoQuery, id))
	if err != nil {
		return photo.Photo{}, mapError(err, photo.ErrNotFound)
	}
	return p, nil
}

// MarkConfirmed sets confirmed_at of the photo identified by id, or returns
// photo.ErrNotFound.
func (r *PhotoRepository) MarkConfirmed(ctx context.Context, id string, at time.Time) (photo.Photo, error) {
	p, err := scanPhoto(r.pool.QueryRow(ctx, confirmPhotoQuery, id, at))
	if err != nil {
		return photo.Photo{}, mapError(err, photo.ErrNotFound)
	}
	return p, nil
}

func scanPhoto(row pgx.Row) (photo.Photo, error) {
	var p photo.Photo
	err := row.Scan(&p.ID, &p.UserID, &p.StorageKey, &p.TakenAt, &p.ConfirmedAt, &p.CreatedAt)
	return p, err
}
