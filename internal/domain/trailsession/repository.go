package trailsession

import "context"

// Repository persists trail sessions.
type Repository interface {
	// Save creates the session r.ID, or completes it while it is in
	// progress, in one atomic step. A finished session is left as it is. A
	// trail that r.UserID cannot see is left out, and a visibility never
	// given is private. It returns the stored session, without its path, and
	// whether it was created, or ErrIDTaken when the session belongs to
	// someone else.
	Save(ctx context.Context, r Recording) (s Session, created bool, err error)
	// GetByID returns the session identified by id, or ErrNotFound.
	GetByID(ctx context.Context, id string) (Session, error)
	// ListByUser returns the sessions of userID without their paths, most
	// recently started first.
	ListByUser(ctx context.Context, userID string, limit, offset int) (Page, error)
	// Update applies changes to the session id and returns it.
	Update(ctx context.Context, id string, changes Changes) (Session, error)
	// Delete removes the session id. Its observations are kept.
	Delete(ctx context.Context, id string) error
}
