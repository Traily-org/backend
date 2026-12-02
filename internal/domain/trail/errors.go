package trail

import "github.com/traily-org/server/internal/pkg/apperror"

// Sentinel errors returned by the trail domain. They are compared by identity
// with errors.Is and carry their own API error code.
var (
	// ErrNotFound is returned when no trail matches the requested identifier.
	ErrNotFound = apperror.NotFound("trail not found")
	// ErrUserRequired is returned when a trail is created without an owner.
	ErrUserRequired = apperror.Validation("user_id is required")
	// ErrNameRequired is returned when a trail has a blank name.
	ErrNameRequired = apperror.Validation("name is required")
	// ErrInvalidDifficulty is returned for a difficulty that is not supported.
	ErrInvalidDifficulty = apperror.Validation("difficulty must be one of: easy, moderate, hard, expert")
	// ErrInvalidDistance is returned for a negative distance.
	ErrInvalidDistance = apperror.Validation("distance_meters must not be negative")
	// ErrInvalidElevation is returned for a negative elevation gain or loss.
	ErrInvalidElevation = apperror.Validation("elevation gain and loss must not be negative")
	// ErrInvalidDuration is returned for a negative estimated duration.
	ErrInvalidDuration = apperror.Validation("estimated_duration_seconds must not be negative")
	// ErrPathTooShort is returned when the path has fewer than MinPathPoints points.
	ErrPathTooShort = apperror.Validation("path must contain at least 2 points")
	// ErrInvalidCoordinate is returned for a longitude outside [-180, 180] or a
	// latitude outside [-90, 90].
	ErrInvalidCoordinate = apperror.Validation("path coordinates must be within longitude [-180, 180] and latitude [-90, 90]")
	// ErrLocationTooLong is returned for a location over MaxLocationLength.
	ErrLocationTooLong = apperror.Validation("location must be at most 200 characters")
	// ErrPhotoNotUsable is returned for a photo that is not a confirmed
	// photo of the user.
	ErrPhotoNotUsable = apperror.Validation("photo must be a confirmed photo of yours")
	// ErrNotCreator is returned when someone else than its creator adds a
	// point of interest to a trail they can see.
	ErrNotCreator = apperror.Forbidden("only the creator of the trail can add points of interest")
	// ErrLabelRequired is returned for a point of interest with a blank
	// label.
	ErrLabelRequired = apperror.Validation("label is required")
	// ErrLabelTooLong is returned for a label over MaxWaypointLabel.
	ErrLabelTooLong = apperror.Validation("label must be at most 200 characters")
	// ErrWaypointDescriptionTooLong is returned for a description over
	// MaxWaypointDescription.
	ErrWaypointDescriptionTooLong = apperror.Validation("description must be at most 2000 characters")
)
