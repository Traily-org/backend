package trailsession

import (
	"context"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/trail"
)

// Service records and reads trail sessions.
type Service struct {
	repo Repository
	now  func() time.Time
}

// NewService returns a Service backed by repo.
func NewService(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

// Save records what the phone knows of a hike, and reports whether the
// session is new. Sending the same recording again changes nothing: a
// session is only completed while it is in progress, so a late start cannot
// erase its results, nor a repeated end undo a change of visibility.
func (s *Service) Save(ctx context.Context, r Recording) (Session, bool, error) {
	if err := s.validate(&r); err != nil {
		return Session{}, false, err
	}
	return s.repo.Save(ctx, r)
}

func (s *Service) validate(r *Recording) error {
	id, err := uuid.Parse(r.ID)
	if err != nil || id.Version() != 4 {
		return ErrInvalidID
	}
	r.ID = id.String()

	latest := s.now().Add(maxClockSkew)
	if r.StartedAt.After(latest) {
		return ErrStartedInFuture
	}
	if r.EndedAt == nil {
		if r.hasResults() {
			return ErrResultsBeforeEnd
		}
		return nil
	}

	r.Note = cleanNote(r.Note)
	switch {
	case r.EndedAt.After(latest):
		return ErrEndedInFuture
	case r.EndedAt.Before(r.StartedAt):
		return ErrEndsBeforeStart
	case r.DistanceMeters == nil || r.MovingTimeSeconds == nil:
		return ErrMissingResults
	case !isFiniteNonNegative(*r.DistanceMeters):
		return ErrInvalidDistance
	case *r.MovingTimeSeconds < 0 || *r.MovingTimeSeconds > math.MaxInt32:
		return ErrInvalidMovingTime
	case r.ElevationGainMeters != nil && !isFiniteNonNegative(*r.ElevationGainMeters),
		r.ElevationLossMeters != nil && !isFiniteNonNegative(*r.ElevationLossMeters):
		return ErrInvalidElevation
	case r.Visibility != "" && !r.Visibility.Valid():
		return ErrInvalidVisibility
	case noteTooLong(r.Note):
		return ErrNoteTooLong
	}
	return validatePath(r.Path)
}

// validatePath accepts no path at all: a hike without any GPS fix is still
// worth keeping.
func validatePath(path []trail.Coordinate) error {
	if path == nil {
		return nil
	}
	if len(path) < trail.MinPathPoints {
		return ErrPathTooShort
	}
	for _, c := range path {
		if !observation.Coordinate(c).Valid() {
			return ErrInvalidCoordinate
		}
	}
	return nil
}

// Get returns the session id as seen by viewerID: a session they cannot see
// is answered ErrNotFound, so its existence is not disclosed.
func (s *Service) Get(ctx context.Context, viewerID, id string) (Session, error) {
	session, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Session{}, err
	}
	if !session.VisibleTo(viewerID) {
		return Session{}, ErrNotFound
	}
	return session, nil
}

// ListMine returns a page of the sessions of userID, most recently started
// first, without their paths. An out-of-range limit is replaced by
// DefaultLimit or MaxLimit, a negative offset by 0.
func (s *Service) ListMine(ctx context.Context, userID string, limit, offset int) (Page, error) {
	switch {
	case limit <= 0:
		limit = DefaultLimit
	case limit > MaxLimit:
		limit = MaxLimit
	}
	return s.repo.ListByUser(ctx, userID, limit, max(offset, 0))
}

// Update applies changes to the session id of userID. Someone else's session
// is answered ErrNotFound.
func (s *Service) Update(ctx context.Context, userID, id string, changes Changes) (Session, error) {
	session, err := s.owned(ctx, userID, id)
	if err != nil {
		return Session{}, err
	}
	if changes.Visibility != nil && !changes.Visibility.Valid() {
		return Session{}, ErrInvalidVisibility
	}
	if changes.Note != nil {
		note := strings.TrimSpace(*changes.Note)
		changes.Note = &note
	}
	if noteTooLong(changes.Note) {
		return Session{}, ErrNoteTooLong
	}
	if changes.Note == nil && changes.Visibility == nil {
		return session, nil
	}
	return s.repo.Update(ctx, id, changes)
}

// Delete removes the session id of userID. The observations made during the
// hike are kept. Someone else's session is answered ErrNotFound.
func (s *Service) Delete(ctx context.Context, userID, id string) error {
	if _, err := s.owned(ctx, userID, id); err != nil {
		return err
	}
	return s.repo.Delete(ctx, id)
}

// owned returns the session id when it belongs to userID, ErrNotFound
// otherwise.
func (s *Service) owned(ctx context.Context, userID, id string) (Session, error) {
	session, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Session{}, err
	}
	if session.UserID != userID {
		return Session{}, ErrNotFound
	}
	return session, nil
}

// cleanNote trims note, and drops it when nothing is left.
func cleanNote(note *string) *string {
	if note == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*note)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func noteTooLong(note *string) bool {
	return note != nil && utf8.RuneCountInString(*note) > MaxNoteLength
}

func isFiniteNonNegative(v float64) bool {
	return v >= 0 && !math.IsInf(v, 0) && !math.IsNaN(v)
}
