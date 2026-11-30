package photo

import (
	"context"
	"io"
	"time"
)

// Repository persists photos.
type Repository interface {
	// Create stores p, whose ID and StorageKey are set, and returns it.
	Create(ctx context.Context, p Photo) (Photo, error)
	// GetByID returns the photo identified by id, or ErrNotFound.
	GetByID(ctx context.Context, id string) (Photo, error)
	// Confirm sets the confirmation date of the photo id, unless it is
	// already set, and returns the photo. confirmed reports whether this
	// call set the date: concurrent calls never both get true.
	Confirm(ctx context.Context, id string) (p Photo, confirmed bool, err error)
	// ListPendingBefore returns at most limit photos never confirmed and
	// created before the given time, oldest first.
	ListPendingBefore(ctx context.Context, before time.Time, limit int) ([]Photo, error)
	// Delete removes the photo id. Deleting a missing photo is not an error.
	Delete(ctx context.Context, id string) error
	// ExistingKeys returns which of keys are the storage key of a photo.
	ExistingKeys(ctx context.Context, keys []string) (map[string]bool, error)
}

// Storage is the object storage holding the photo files.
type Storage interface {
	// PresignUpload returns a request that uploads an object of exactly
	// sizeBytes bytes and of media type contentType under key, valid for ttl.
	PresignUpload(ctx context.Context, key string, contentType ContentType, sizeBytes int64, ttl time.Duration) (Upload, error)
	// Stat describes the object stored under key, or returns
	// ErrObjectNotFound.
	Stat(ctx context.Context, key string) (Object, error)
	// Open returns the content of the object stored under key. The caller
	// closes it.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete removes the object stored under key. Deleting a missing object
	// is not an error.
	Delete(ctx context.Context, key string) error
	// WalkObjects calls fn with the objects whose key starts with prefix,
	// page by page, and stops at the first error fn returns.
	WalkObjects(ctx context.Context, prefix string, fn func(objects []StoredObject) error) error
}
