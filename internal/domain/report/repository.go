package report

import "context"

// Repository persists reports.
type Repository interface {
	// TargetAuthor returns the author of the target as seen by reporterID: a
	// nil author means the target exists but has none. It returns
	// ErrTargetNotFound when the target does not exist or is not visible to
	// reporterID (private or unpublished content of someone else).
	TargetAuthor(ctx context.Context, kind TargetType, id, reporterID string) (*string, error)
	// Create stores r with status pending and returns it, or
	// ErrAlreadyReported when reporterID already has a pending report on the
	// same target.
	Create(ctx context.Context, r Report) (Report, error)
	// Get returns the report identified by id, or ErrNotFound.
	Get(ctx context.Context, id string) (Report, error)
	// List returns the reports matching f, newest first.
	List(ctx context.Context, f Filter) (Page, error)
	// Update sets the status of in.ID, records or clears review metadata and
	// logs the moderation action, returning the updated report or ErrNotFound.
	Update(ctx context.Context, in UpdateInput) (Report, error)
	// Delete removes the report identified by id, or returns ErrNotFound.
	Delete(ctx context.Context, id string) error
}
