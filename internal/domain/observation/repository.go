package observation

import "context"

// NewObservation is a validated observation to store. Its species is
// resolved to an ID of the reference.
type NewObservation struct {
	CreateInput
	SpeciesID *string
}

// Repository persists observations and reads the photos, species and trails
// they refer to.
type Repository interface {
	// PhotoOwner returns the owner of the photo and whether its upload is
	// confirmed, or ErrPhotoNotFound.
	PhotoOwner(ctx context.Context, photoID string) (ownerID string, confirmed bool, err error)
	// ResolveSpecies returns the ID of the species ref designates, or
	// ErrSpeciesNotFound.
	ResolveSpecies(ctx context.Context, ref SpeciesRef) (string, error)
	// TrailVisible reports whether the trail exists and userID can see it:
	// published, or theirs.
	TrailVisible(ctx context.Context, trailID, userID string) (bool, error)
	// OwnsTrailSession reports whether the trail session exists and belongs
	// to userID.
	OwnsTrailSession(ctx context.Context, sessionID, userID string) (bool, error)
	// Create stores o with status pending and returns it, or
	// ErrPhotoAlreadyObserved.
	Create(ctx context.Context, o NewObservation) (Observation, error)
	// GetByID returns the observation identified by id, or ErrNotFound.
	GetByID(ctx context.Context, id string) (Observation, error)
	// ListByUser returns the observations of userID matching f, most
	// recently observed first.
	ListByUser(ctx context.Context, userID string, f Filter) (Page, error)
	// Update sets the species when speciesID is not nil, which puts the
	// observation back to pending, and the visibility when it is not nil,
	// then returns the observation.
	Update(ctx context.Context, id string, speciesID *string, visibility *Visibility) (Observation, error)
	// Delete removes the observation id.
	Delete(ctx context.Context, id string) error
}
