package photo

import (
	"errors"
	"strconv"

	"github.com/traily-org/server/internal/pkg/apperror"
)

// ErrObjectNotFound is returned by Storage.Stat when no object has the key.
var ErrObjectNotFound = errors.New("object not found")

// Sentinel errors returned by the photo domain.
var (
	// ErrNotFound is returned when no photo matches the identifier, or when
	// it belongs to someone else.
	ErrNotFound = apperror.NotFound("photo not found")
	// ErrUnsupportedContentType is returned for a media type that is not a
	// supported image format.
	ErrUnsupportedContentType = apperror.Validation("content_type must be one of: image/jpeg, image/png, image/webp, image/heic")
	// ErrInvalidSize is returned for an empty or too large photo.
	ErrInvalidSize = apperror.Validation("size_bytes must be between 1 and " + strconv.Itoa(MaxSizeBytes))
	// ErrNotUploaded is returned when confirming a photo whose file is not in
	// the storage yet.
	ErrNotUploaded = apperror.Conflict("photo has not been uploaded yet")
	// ErrUploadMismatch is returned when the stored file does not match the
	// upload that was asked for.
	ErrUploadMismatch = apperror.Validation("uploaded file does not match the requested upload")
)
