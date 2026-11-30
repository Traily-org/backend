package postgres

import (
	"context"
	"errors"
	"time"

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
		SET confirmed_at = now()
		WHERE id = $1 AND confirmed_at IS NULL
		RETURNING ` + photoColumns

	listPendingPhotosQuery = `
		SELECT ` + photoColumns + `
		FROM photos
		WHERE confirmed_at IS NULL AND created_at < $1
		ORDER BY created_at, id
		LIMIT $2`

	deletePhotoQuery = `DELETE FROM photos WHERE id = $1`

	existingStorageKeysQuery = `SELECT storage_key FROM photos WHERE storage_key = ANY($1)`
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
func (r *PhotoRepository) Confirm(ctx context.Context, id string) (photo.Photo, bool, error) {
	p, err := scanPhoto(r.pool.QueryRow(ctx, confirmPhotoQuery, id))
	if errors.Is(err, pgx.ErrNoRows) {
		// Already confirmed, by an earlier or a concurrent call, or missing.
		p, err = r.GetByID(ctx, id)
		return p, false, err
	}
	if err != nil {
		return photo.Photo{}, false, mapError(err, photo.ErrNotFound)
	}
	return p, true, nil
}

// ListPendingBefore returns at most limit photos never confirmed and created
// before the given time, oldest first.
func (r *PhotoRepository) ListPendingBefore(ctx context.Context, before time.Time, limit int) ([]photo.Photo, error) {
	rows, err := r.pool.Query(ctx, listPendingPhotosQuery, before, limit)
	if err != nil {
		return nil, mapError(err, photo.ErrNotFound)
	}
	defer rows.Close()

	photos := []photo.Photo{}
	for rows.Next() {
		p, err := scanPhoto(rows)
		if err != nil {
			return nil, mapError(err, photo.ErrNotFound)
		}
		photos = append(photos, p)
	}
	if err := rows.Err(); err != nil {
		return nil, mapError(err, photo.ErrNotFound)
	}
	return photos, nil
}

// Delete removes the photo id. Deleting a missing photo is not an error.
func (r *PhotoRepository) Delete(ctx context.Context, id string) error {
	if _, err := r.pool.Exec(ctx, deletePhotoQuery, id); err != nil {
		return mapError(err, photo.ErrNotFound)
	}
	return nil
}

// ExistingKeys returns which of keys are the storage key of a photo.
func (r *PhotoRepository) ExistingKeys(ctx context.Context, keys []string) (map[string]bool, error) {
	rows, err := r.pool.Query(ctx, existingStorageKeysQuery, keys)
	if err != nil {
		return nil, mapError(err, photo.ErrNotFound)
	}
	defer rows.Close()

	existing := make(map[string]bool, len(keys))
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, mapError(err, photo.ErrNotFound)
		}
		existing[key] = true
	}
	if err := rows.Err(); err != nil {
		return nil, mapError(err, photo.ErrNotFound)
	}
	return existing, nil
}

func scanPhoto(row pgx.Row) (photo.Photo, error) {
	var p photo.Photo
	err := row.Scan(&p.ID, &p.UserID, &p.StorageKey, &p.ConfirmedAt, &p.CreatedAt)
	return p, err
}
