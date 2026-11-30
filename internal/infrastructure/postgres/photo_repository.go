package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/photo"
)

const (
	photoColumns = `id::text, user_id::text, storage_key, confirmed_at, created_at`

	createPhotoQuery = `
		INSERT INTO photos (id, user_id, storage_key)
		VALUES ($1, $2, $3)
		RETURNING ` + photoColumns

	getPhotoQuery = `SELECT ` + photoColumns + ` FROM photos WHERE id = $1`

	confirmPhotoQuery = `
		UPDATE photos
		SET confirmed_at = COALESCE(confirmed_at, now())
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

// Create inserts p and returns the stored photo.
func (r *PhotoRepository) Create(ctx context.Context, p photo.Photo) (photo.Photo, error) {
	created, err := scanPhoto(r.pool.QueryRow(ctx, createPhotoQuery, p.ID, p.UserID, p.StorageKey))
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

// Confirm sets the confirmation date of the photo id if it is not set yet,
// and returns the photo, or photo.ErrNotFound.
func (r *PhotoRepository) Confirm(ctx context.Context, id string) (photo.Photo, error) {
	p, err := scanPhoto(r.pool.QueryRow(ctx, confirmPhotoQuery, id))
	if err != nil {
		return photo.Photo{}, mapError(err, photo.ErrNotFound)
	}
	return p, nil
}

func scanPhoto(row pgx.Row) (photo.Photo, error) {
	var p photo.Photo
	err := row.Scan(&p.ID, &p.UserID, &p.StorageKey, &p.ConfirmedAt, &p.CreatedAt)
	return p, err
}
