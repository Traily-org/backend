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
	// already set, and returns the photo.
	Confirm(ctx context.Context, id string) (Photo, error)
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
}
