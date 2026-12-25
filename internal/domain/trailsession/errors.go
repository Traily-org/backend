package trailsession

import "github.com/traily-org/server/internal/pkg/apperror"

// Errors returned by the trail session domain.
var (
	// ErrNotFound is returned when no session matches the identifier, or when
	// it is not visible to the viewer.
	ErrNotFound = apperror.NotFound("trail session not found")
	// ErrIDTaken is returned when the identifier chosen by the client is
	// already the one of someone else's session.
	ErrIDTaken = apperror.Conflict("trail session id is already used")
	// ErrInvalidID is returned for an identifier that is not a UUID v4.
	ErrInvalidID = apperror.Validation("id must be a UUID v4")
	// ErrStartedInFuture is returned for a session dated in the future.
	ErrStartedInFuture = apperror.Validation("started_at must not be in the future")
	// ErrEndedInFuture is returned for a session ending in the future.
	ErrEndedInFuture = apperror.Validation("ended_at must not be in the future")
	// ErrEndsBeforeStart is returned when a session ends before it starts.
	ErrEndsBeforeStart = apperror.Validation("ended_at must not be before started_at")
	// ErrMissingResults is returned when a session ends without its distance
	// or its moving time.
	ErrMissingResults = apperror.Validation("distance_meters and moving_time_seconds are required with ended_at")
	// ErrResultsBeforeEnd is returned when results are given without an end.
	ErrResultsBeforeEnd = apperror.Validation("the results of a session are given with ended_at")
	// ErrInvalidDistance is returned for a negative distance.
	ErrInvalidDistance = apperror.Validation("distance_meters must not be negative")
	// ErrInvalidElevation is returned for a negative elevation gain or loss.
	ErrInvalidElevation = apperror.Validation("elevation gain and loss must not be negative")
	// ErrInvalidMovingTime is returned for a moving time out of range.
	ErrInvalidMovingTime = apperror.Validation("moving_time_seconds must be between 0 and 2147483647")
	// ErrPathTooShort is returned when the path has a single point.
	ErrPathTooShort = apperror.Validation("path must contain at least 2 points")
	// ErrInvalidCoordinate is returned for a position out of range.
	ErrInvalidCoordinate = apperror.Validation("path coordinates must be within longitude [-180, 180] and latitude [-90, 90]")
	// ErrNoteTooLong is returned for a note longer than MaxNoteLength.
	ErrNoteTooLong = apperror.Validation("note must not exceed 500 characters")
	// ErrInvalidVisibility is returned for an unknown visibility.
	ErrInvalidVisibility = apperror.Validation("visibility must be one of: private, friends, public")
)
