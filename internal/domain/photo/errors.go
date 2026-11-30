package photo

import "github.com/traily-org/server/internal/pkg/apperror"

// Sentinel errors returned by the photo domain. They are compared by identity
// with errors.Is and carry their own API error code.
var (
	// ErrNotFound is returned when no photo matches, including a photo owned
	// by another user, so that callers cannot probe other users' photos.
	ErrNotFound = apperror.NotFound("photo not found")
	// ErrInvalidSize is returned when the announced file size is not between
	// 1 byte and MaxSizeBytes.
	ErrInvalidSize = apperror.Validation("size_bytes must be between 1 and 10485760")
	// ErrAlreadyConfirmed is returned when an upload URL is requested for a
	// photo whose file is already stored.
	ErrAlreadyConfirmed = apperror.Conflict("photo already uploaded")
	// ErrNotUploaded is returned by Confirm when the file is not in object
	// storage yet.
	ErrNotUploaded = apperror.Conflict("photo file not uploaded yet")
)
