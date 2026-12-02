package trail

import (
	"context"
	"math"
	"strings"
	"unicode/utf8"
)

// MinPathPoints is the minimum number of points of a trail path.
const MinPathPoints = 2

// Service implements the trail business logic on top of a Repository.
type Service struct {
	repo   Repository
	signer PhotoSigner
}

// SetPhotoSigner registers what gives readable URLs to the photos of trails.
// Without one, photos are returned without URL.
func (s *Service) SetPhotoSigner(signer PhotoSigner) {
	s.signer = signer
}

// NewService returns a Service backed by repo.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// Get returns the trail identified by id as seen by viewerID, or ErrNotFound.
// An unpublished trail is private: only its owner sees it, anyone else gets
// ErrNotFound so its existence is not disclosed.
func (s *Service) Get(ctx context.Context, viewerID, id string) (Trail, error) {
	t, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Trail{}, err
	}
	if !t.IsPublished && !t.OwnedBy(viewerID) {
		return Trail{}, ErrNotFound
	}

	if err := s.sign(ctx, t.Cover); err != nil {
		return Trail{}, err
	}
	return t, nil
}

// ListByUser returns the trails saved by userID as seen by viewerID, most
// recent first: all of them for the owner, only the published ones for anyone
// else. It returns ErrUserRequired when userID is empty.
func (s *Service) ListByUser(ctx context.Context, viewerID, userID string) ([]Trail, error) {
	if userID == "" {
		return nil, ErrUserRequired
	}

	trails, err := s.repo.ListByUserID(ctx, userID, viewerID == userID)
	if err != nil {
		return nil, err
	}
	for i := range trails {
		if err := s.sign(ctx, trails[i].Cover); err != nil {
			return nil, err
		}
	}
	return trails, nil
}

// Create validates t and saves it. The trail must have an owner, a name, a
// path of at least MinPathPoints valid coordinates and non-negative metrics.
// A missing difficulty defaults to DifficultyModerate. Trails created through
// the service are never official: that flag is reserved to curated content.
func (s *Service) Create(ctx context.Context, t Trail) (Trail, error) {
	t.Name = strings.TrimSpace(t.Name)
	if t.Difficulty == "" {
		t.Difficulty = DifficultyModerate
	}
	t.IsOfficial = false

	if t.Location != nil {
		location := strings.TrimSpace(*t.Location)
		t.Location = &location
		if location == "" {
			t.Location = nil
		}
	}

	if err := validate(t); err != nil {
		return Trail{}, err
	}
	if t.Cover != nil {
		if err := s.checkPhoto(ctx, t.Cover.ID, *t.UserID); err != nil {
			return Trail{}, err
		}
	}

	created, err := s.repo.Create(ctx, t)
	if err != nil {
		return Trail{}, err
	}
	if err := s.sign(ctx, created.Cover); err != nil {
		return Trail{}, err
	}
	return created, nil
}

// Waypoints returns the points of interest of the trail id as seen by
// viewerID, in order. They follow the visibility of the trail.
func (s *Service) Waypoints(ctx context.Context, viewerID, id string) ([]Waypoint, error) {
	if _, err := s.Get(ctx, viewerID, id); err != nil {
		return nil, err
	}
	waypoints, err := s.repo.ListWaypoints(ctx, id)
	if err != nil {
		return nil, err
	}
	for i := range waypoints {
		if err := s.sign(ctx, waypoints[i].Photo); err != nil {
			return nil, err
		}
	}
	return waypoints, nil
}

// AddWaypoint appends a point of interest to the trail id. Only the creator
// of the trail can: anyone else gets ErrNotCreator, or ErrNotFound when they
// cannot see the trail.
func (s *Service) AddWaypoint(ctx context.Context, userID, id string, in WaypointInput) (Waypoint, error) {
	t, err := s.Get(ctx, userID, id)
	if err != nil {
		return Waypoint{}, err
	}
	if !t.OwnedBy(userID) {
		return Waypoint{}, ErrNotCreator
	}

	in.Label = strings.TrimSpace(in.Label)
	switch {
	case in.Label == "":
		return Waypoint{}, ErrLabelRequired
	case utf8.RuneCountInString(in.Label) > MaxWaypointLabel:
		return Waypoint{}, ErrLabelTooLong
	case in.Description != nil && utf8.RuneCountInString(*in.Description) > MaxWaypointDescription:
		return Waypoint{}, ErrWaypointDescriptionTooLong
	case !validCoordinate(in.Location):
		return Waypoint{}, ErrInvalidCoordinate
	}
	if in.PhotoID != nil {
		if err := s.checkPhoto(ctx, *in.PhotoID, userID); err != nil {
			return Waypoint{}, err
		}
	}

	w, err := s.repo.AddWaypoint(ctx, id, in)
	if err != nil {
		return Waypoint{}, err
	}
	if err := s.sign(ctx, w.Photo); err != nil {
		return Waypoint{}, err
	}
	return w, nil
}

// checkPhoto returns ErrPhotoNotUsable unless photoID is a confirmed photo of
// userID.
func (s *Service) checkPhoto(ctx context.Context, photoID, userID string) error {
	usable, err := s.repo.PhotoUsable(ctx, photoID, userID)
	if err != nil {
		return err
	}
	if !usable {
		return ErrPhotoNotUsable
	}
	return nil
}

// sign sets the readable URL of p, when p is set and a signer is registered.
func (s *Service) sign(ctx context.Context, p *Photo) error {
	if p == nil || s.signer == nil {
		return nil
	}
	url, expiresAt, err := s.signer.PresignDownload(ctx, p.StorageKey, PhotoURLTTL)
	if err != nil {
		return err
	}
	p.URL, p.URLExpiresAt = url, expiresAt
	return nil
}

func validate(t Trail) error {
	switch {
	case t.UserID == nil || *t.UserID == "":
		return ErrUserRequired
	case t.Name == "":
		return ErrNameRequired
	case !t.Difficulty.Valid():
		return ErrInvalidDifficulty
	case !isFiniteNonNegative(t.DistanceMeters):
		return ErrInvalidDistance
	case !isFiniteNonNegative(t.ElevationGainMeters), !isFiniteNonNegative(t.ElevationLossMeters):
		return ErrInvalidElevation
	case t.EstimatedDurationSeconds != nil && *t.EstimatedDurationSeconds < 0:
		return ErrInvalidDuration
	case len(t.Path) < MinPathPoints:
		return ErrPathTooShort
	case t.Location != nil && utf8.RuneCountInString(*t.Location) > MaxLocationLength:
		return ErrLocationTooLong
	}

	for _, c := range t.Path {
		if !validCoordinate(c) {
			return ErrInvalidCoordinate
		}
	}

	return nil
}

func isFiniteNonNegative(v float64) bool {
	return v >= 0 && !math.IsInf(v, 0) && !math.IsNaN(v)
}

func validCoordinate(c Coordinate) bool {
	return c.Longitude >= -180 && c.Longitude <= 180 &&
		c.Latitude >= -90 && c.Latitude <= 90
}
