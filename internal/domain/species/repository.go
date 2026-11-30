package species

import "context"

// Repository reads the species reference.
type Repository interface {
	// GetByID returns the species identified by id, or ErrNotFound.
	GetByID(ctx context.Context, id string) (Species, error)
	// List returns the species matching f, sorted by common name.
	List(ctx context.Context, f Filter) (Page, error)
}
