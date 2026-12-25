package observation

import (
	"context"
	"math"
	"strings"
	"time"
)

// Service records and reads observations.
type Service struct {
	repo Repository
	now  func() time.Time
}

// NewService returns a Service backed by repo.
func NewService(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

// Create records an observation of in.UserID. The photo must be a confirmed
// photo of the user, with no observation yet; the species, when given, must
// be in the reference; the trail, when given, must be visible to the user;
// the trail session, when given, must be theirs.
func (s *Service) Create(ctx context.Context, in CreateInput) (Observation, error) {
	if err := s.validate(&in); err != nil {
		return Observation{}, err
	}

	owner, confirmed, err := s.repo.PhotoOwner(ctx, in.PhotoID)
	if err != nil {
		return Observation{}, err
	}
	if owner != in.UserID {
		return Observation{}, ErrPhotoNotFound
	}
	if !confirmed {
		return Observation{}, ErrPhotoNotConfirmed
	}

	speciesID, err := s.resolve(ctx, in.Species)
	if err != nil {
		return Observation{}, err
	}

	if in.TrailID != nil {
		visible, err := s.repo.TrailVisible(ctx, *in.TrailID, in.UserID)
		if err != nil {
			return Observation{}, err
		}
		if !visible {
			return Observation{}, ErrTrailNotFound
		}
	}

	if in.TrailSessionID != nil {
		owned, err := s.repo.OwnsTrailSession(ctx, *in.TrailSessionID, in.UserID)
		if err != nil {
			return Observation{}, err
		}
		if !owned {
			return Observation{}, ErrTrailSessionNotFound
		}
	}

	return s.repo.Create(ctx, NewObservation{CreateInput: in, SpeciesID: speciesID})
}

func (s *Service) validate(in *CreateInput) error {
	if !in.Location.Valid() {
		return ErrInvalidLocation
	}
	if in.Confidence != nil && (math.IsNaN(*in.Confidence) || *in.Confidence < 0 || *in.Confidence > 1) {
		return ErrInvalidConfidence
	}
	if in.AltitudeMeters != nil && (math.IsNaN(*in.AltitudeMeters) || math.IsInf(*in.AltitudeMeters, 0)) {
		return ErrInvalidAltitude
	}
	now := s.now()
	if in.ObservedAt == nil {
		in.ObservedAt = &now
	} else if in.ObservedAt.After(now.Add(maxClockSkew)) {
		return ErrObservedInFuture
	}
	if in.Visibility == "" {
		in.Visibility = VisibilityPublic
	}
	if !in.Visibility.Valid() {
		return ErrInvalidVisibility
	}
	return nil
}

// resolve returns the ID of the species ref designates, or nil for a nil
// ref.
func (s *Service) resolve(ctx context.Context, ref *SpeciesRef) (*string, error) {
	if ref == nil {
		return nil, nil
	}
	ref.ScientificName = strings.TrimSpace(ref.ScientificName)
	if (ref.ID == "") == (ref.ScientificName == "") {
		return nil, ErrAmbiguousSpecies
	}
	id, err := s.repo.ResolveSpecies(ctx, *ref)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// Get returns the observation id as seen by viewerID: an observation that is
// not public is answered ErrNotFound to anyone but its author.
func (s *Service) Get(ctx context.Context, viewerID, id string) (Observation, error) {
	o, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Observation{}, err
	}
	if !o.VisibleTo(viewerID) {
		return Observation{}, ErrNotFound
	}
	return o, nil
}

// ListMine returns a page of the observations of userID, most recently
// observed first. An out-of-range limit is replaced by DefaultLimit or
// MaxLimit, a negative offset by 0.
func (s *Service) ListMine(ctx context.Context, userID string, f Filter) (Page, error) {
	if f.Category != nil && !f.Category.Valid() {
		return Page{}, ErrInvalidCategory
	}
	switch {
	case f.Limit <= 0:
		f.Limit = DefaultLimit
	case f.Limit > MaxLimit:
		f.Limit = MaxLimit
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	return s.repo.ListByUser(ctx, userID, f)
}

// Update applies changes to the observation id of userID. Changing the
// species puts the observation back to pending validation. Someone else's
// observation is answered ErrNotFound.
func (s *Service) Update(ctx context.Context, userID, id string, changes Changes) (Observation, error) {
	o, err := s.owned(ctx, userID, id)
	if err != nil {
		return Observation{}, err
	}
	if changes.Visibility != nil && !changes.Visibility.Valid() {
		return Observation{}, ErrInvalidVisibility
	}
	speciesID, err := s.resolve(ctx, changes.Species)
	if err != nil {
		return Observation{}, err
	}
	if speciesID == nil && changes.Visibility == nil {
		return o, nil
	}
	return s.repo.Update(ctx, id, speciesID, changes.Visibility)
}

// Delete removes the observation id of userID. Its photo is kept. Someone
// else's observation is answered ErrNotFound.
func (s *Service) Delete(ctx context.Context, userID, id string) error {
	if _, err := s.owned(ctx, userID, id); err != nil {
		return err
	}
	return s.repo.Delete(ctx, id)
}

// owned returns the observation id when userID is its author, ErrNotFound
// otherwise.
func (s *Service) owned(ctx context.Context, userID, id string) (Observation, error) {
	o, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Observation{}, err
	}
	if o.UserID != userID {
		return Observation{}, ErrNotFound
	}
	return o, nil
}
