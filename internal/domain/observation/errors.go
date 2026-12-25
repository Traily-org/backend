package observation

import "github.com/traily-org/server/internal/pkg/apperror"

// Errors returned by the observation domain.
var (
	// ErrNotFound is returned when no observation matches the identifier,
	// or when it is not visible to the viewer.
	ErrNotFound = apperror.NotFound("observation not found")
	// ErrPhotoNotFound is returned when the photo does not exist or belongs
	// to someone else.
	ErrPhotoNotFound = apperror.NotFound("photo not found")
	// ErrPhotoNotConfirmed is returned when the upload of the photo is not
	// confirmed yet.
	ErrPhotoNotConfirmed = apperror.Conflict("photo has not been uploaded yet")
	// ErrPhotoAlreadyObserved is returned when the photo already has an
	// observation.
	ErrPhotoAlreadyObserved = apperror.Conflict("photo already has an observation")
	// ErrSpeciesNotFound is returned when the species is not in the
	// reference.
	ErrSpeciesNotFound = apperror.Validation("species is not in the reference")
	// ErrAmbiguousSpecies is returned when a species is given both by ID and
	// by scientific name, or by neither.
	ErrAmbiguousSpecies = apperror.Validation("give the species by species_id or by scientific_name, not both")
	// ErrTrailNotFound is returned when the trail does not exist or is not
	// visible to the user.
	ErrTrailNotFound = apperror.Validation("trail not found")
	// ErrTrailSessionNotFound is returned when the trail session does not
	// exist or belongs to someone else.
	ErrTrailSessionNotFound = apperror.Validation("trail session not found")
	// ErrInvalidLocation is returned for a position out of range.
	ErrInvalidLocation = apperror.Validation("location must be within longitude [-180, 180] and latitude [-90, 90]")
	// ErrInvalidConfidence is returned for a confidence outside [0, 1].
	ErrInvalidConfidence = apperror.Validation("confidence must be between 0 and 1")
	// ErrInvalidAltitude is returned for an altitude that is not a number.
	ErrInvalidAltitude = apperror.Validation("altitude_meters must be a finite number")
	// ErrObservedInFuture is returned for an observation dated in the future.
	ErrObservedInFuture = apperror.Validation("observed_at must not be in the future")
	// ErrInvalidVisibility is returned for an unknown visibility.
	ErrInvalidVisibility = apperror.Validation("visibility must be one of: private, friends, public")
	// ErrInvalidCategory is returned for an unknown category filter.
	ErrInvalidCategory = apperror.Validation("category must be one of: flora, fauna, insect")
)
