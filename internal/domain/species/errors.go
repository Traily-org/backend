package species

import "github.com/traily-org/server/internal/pkg/apperror"

// Errors returned by the species domain.
var (
	// ErrNotFound is returned when no species matches the identifier.
	ErrNotFound = apperror.NotFound("species not found")
	// ErrInvalidCategory is returned for an unknown category filter.
	ErrInvalidCategory = apperror.Validation("category must be one of: flora, fauna, insect")
)
