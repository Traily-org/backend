package observation

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/traily-org/server/internal/domain/species"
)

var now = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// fakeRepository holds one photo, one species and one trail, and keeps the
// observations in memory.
type fakeRepository struct {
	photoOwner     string
	photoConfirmed bool
	speciesID      string
	trailVisible   bool
	sessionOwned   bool
	observations   map[string]Observation
	created        *NewObservation
	updated        bool
	updateSpecies  *string
	updateVis      *Visibility
	deleted        string
	listedFilter   Filter
	createErr      error
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{
		photoOwner:     "alice",
		photoConfirmed: true,
		speciesID:      "bellis",
		trailVisible:   true,
		sessionOwned:   true,
		observations: map[string]Observation{
			"public":  {ID: "public", UserID: "alice", Visibility: VisibilityPublic},
			"private": {ID: "private", UserID: "alice", Visibility: VisibilityPrivate},
			"friends": {ID: "friends", UserID: "alice", Visibility: VisibilityFriends},
		},
	}
}

func (f *fakeRepository) PhotoOwner(_ context.Context, photoID string) (string, bool, error) {
	if photoID != "photo" {
		return "", false, ErrPhotoNotFound
	}
	return f.photoOwner, f.photoConfirmed, nil
}

func (f *fakeRepository) ResolveSpecies(_ context.Context, ref SpeciesRef) (string, error) {
	if ref.ID == f.speciesID || ref.ScientificName == "Bellis perennis" {
		return f.speciesID, nil
	}
	return "", ErrSpeciesNotFound
}

func (f *fakeRepository) TrailVisible(context.Context, string, string) (bool, error) {
	return f.trailVisible, nil
}

func (f *fakeRepository) OwnsTrailSession(context.Context, string, string) (bool, error) {
	return f.sessionOwned, nil
}

func (f *fakeRepository) Create(_ context.Context, o NewObservation) (Observation, error) {
	if f.createErr != nil {
		return Observation{}, f.createErr
	}
	f.created = &o
	return Observation{ID: "new", UserID: o.UserID, Visibility: o.Visibility, ObservedAt: *o.ObservedAt, ValidationStatus: StatusPending}, nil
}

func (f *fakeRepository) GetByID(_ context.Context, id string) (Observation, error) {
	o, ok := f.observations[id]
	if !ok {
		return Observation{}, ErrNotFound
	}
	return o, nil
}

func (f *fakeRepository) ListByUser(_ context.Context, _ string, flt Filter) (Page, error) {
	f.listedFilter = flt
	return Page{Limit: flt.Limit, Offset: flt.Offset}, nil
}

func (f *fakeRepository) Update(_ context.Context, id string, speciesID *string, visibility *Visibility) (Observation, error) {
	f.updated, f.updateSpecies, f.updateVis = true, speciesID, visibility
	return f.observations[id], nil
}

func (f *fakeRepository) Delete(_ context.Context, id string) error {
	f.deleted = id
	return nil
}

func newTestService(repo *fakeRepository) *Service {
	s := NewService(repo)
	s.now = func() time.Time { return now }
	return s
}

func validInput() CreateInput {
	return CreateInput{
		UserID:   "alice",
		PhotoID:  "photo",
		Location: Coordinate{Longitude: 6.13, Latitude: 45.9},
	}
}

func ptr[T any](v T) *T { return &v }

func TestService_Create_Defaults(t *testing.T) {
	repo := newFakeRepository()

	if _, err := newTestService(repo).Create(context.Background(), validInput()); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	got := repo.created
	if got.Visibility != VisibilityPublic || got.ObservedAt == nil || !got.ObservedAt.Equal(now) || got.SpeciesID != nil {
		t.Fatalf("stored %+v, want public, observed now, no species", got)
	}
}

func TestService_Create_ResolvesTheSpecies(t *testing.T) {
	for name, ref := range map[string]SpeciesRef{
		"by id":              {ID: "bellis"},
		"by scientific name": {ScientificName: "  Bellis perennis "},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFakeRepository()
			in := validInput()
			in.Species = &ref

			if _, err := newTestService(repo).Create(context.Background(), in); err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			if repo.created.SpeciesID == nil || *repo.created.SpeciesID != "bellis" {
				t.Fatalf("species = %v, want bellis", repo.created.SpeciesID)
			}
		})
	}
}

func TestService_Create_Errors(t *testing.T) {
	future := now.Add(time.Hour)
	tests := []struct {
		name   string
		mutate func(*CreateInput, *fakeRepository)
		want   error
	}{
		{"unknown photo", func(in *CreateInput, _ *fakeRepository) { in.PhotoID = "nope" }, ErrPhotoNotFound},
		{"photo of someone else", func(_ *CreateInput, r *fakeRepository) { r.photoOwner = "bob" }, ErrPhotoNotFound},
		{"photo not confirmed", func(_ *CreateInput, r *fakeRepository) { r.photoConfirmed = false }, ErrPhotoNotConfirmed},
		{"unknown species", func(in *CreateInput, _ *fakeRepository) { in.Species = &SpeciesRef{ScientificName: "Licornus"} }, ErrSpeciesNotFound},
		{"species twice", func(in *CreateInput, _ *fakeRepository) {
			in.Species = &SpeciesRef{ID: "bellis", ScientificName: "Bellis perennis"}
		}, ErrAmbiguousSpecies},
		{"empty species", func(in *CreateInput, _ *fakeRepository) { in.Species = &SpeciesRef{ScientificName: "  "} }, ErrAmbiguousSpecies},
		{"hidden trail", func(in *CreateInput, r *fakeRepository) { in.TrailID = ptr("t"); r.trailVisible = false }, ErrTrailNotFound},
		{"longitude", func(in *CreateInput, _ *fakeRepository) { in.Location.Longitude = 181 }, ErrInvalidLocation},
		{"latitude", func(in *CreateInput, _ *fakeRepository) { in.Location.Latitude = -91 }, ErrInvalidLocation},
		{"confidence over 1", func(in *CreateInput, _ *fakeRepository) { in.Confidence = ptr(1.01) }, ErrInvalidConfidence},
		{"confidence NaN", func(in *CreateInput, _ *fakeRepository) { in.Confidence = ptr(math.NaN()) }, ErrInvalidConfidence},
		{"altitude infinite", func(in *CreateInput, _ *fakeRepository) { in.AltitudeMeters = ptr(math.Inf(1)) }, ErrInvalidAltitude},
		{"observed in the future", func(in *CreateInput, _ *fakeRepository) { in.ObservedAt = &future }, ErrObservedInFuture},
		{"unknown visibility", func(in *CreateInput, _ *fakeRepository) { in.Visibility = "everyone" }, ErrInvalidVisibility},
		{"photo already observed", func(_ *CreateInput, r *fakeRepository) { r.createErr = ErrPhotoAlreadyObserved }, ErrPhotoAlreadyObserved},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			in := validInput()
			tt.mutate(&in, repo)

			_, err := newTestService(repo).Create(context.Background(), in)

			if !errors.Is(err, tt.want) {
				t.Fatalf("Create() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestService_Create_AcceptsAClockSkewAndBoundaries(t *testing.T) {
	in := validInput()
	in.ObservedAt = ptr(now.Add(2 * time.Minute))
	in.Confidence = ptr(1.0)
	in.Location = Coordinate{Longitude: -180, Latitude: 90}

	if _, err := newTestService(newFakeRepository()).Create(context.Background(), in); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
}

func TestService_Get_Visibility(t *testing.T) {
	tests := []struct {
		id, viewer string
		visible    bool
	}{
		{"public", "bob", true},
		{"private", "bob", false},
		{"friends", "bob", false},
		{"private", "alice", true},
		{"friends", "alice", true},
	}

	for _, tt := range tests {
		_, err := newTestService(newFakeRepository()).Get(context.Background(), tt.viewer, tt.id)
		if visible := err == nil; visible != tt.visible {
			t.Errorf("Get(%s, %s) error = %v, want visible=%v", tt.viewer, tt.id, err, tt.visible)
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%s, %s) error = %v, want %v", tt.viewer, tt.id, err, ErrNotFound)
		}
	}
}

func TestService_ListMine_NormalizesTheFilter(t *testing.T) {
	flora := species.CategoryFlora
	tests := []struct {
		in                    Filter
		wantLimit, wantOffset int
	}{
		{Filter{}, DefaultLimit, 0},
		{Filter{Limit: MaxLimit + 1, Offset: -3}, MaxLimit, 0},
		{Filter{Limit: 5, Offset: 10, Category: &flora}, 5, 10},
	}

	for _, tt := range tests {
		repo := newFakeRepository()
		if _, err := newTestService(repo).ListMine(context.Background(), "alice", tt.in); err != nil {
			t.Fatalf("ListMine() error = %v", err)
		}
		if repo.listedFilter.Limit != tt.wantLimit || repo.listedFilter.Offset != tt.wantOffset {
			t.Errorf("filter = %+v, want limit %d offset %d", repo.listedFilter, tt.wantLimit, tt.wantOffset)
		}
	}

	fungi := species.Category("fungi")
	if _, err := newTestService(newFakeRepository()).ListMine(context.Background(), "alice", Filter{Category: &fungi}); !errors.Is(err, ErrInvalidCategory) {
		t.Fatalf("ListMine(fungi) error = %v, want %v", err, ErrInvalidCategory)
	}
}

func TestService_Update(t *testing.T) {
	repo := newFakeRepository()
	private := VisibilityPrivate

	_, err := newTestService(repo).Update(context.Background(), "alice", "public", Changes{
		Species:    &SpeciesRef{ScientificName: "Bellis perennis"},
		Visibility: &private,
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if repo.updateSpecies == nil || *repo.updateSpecies != "bellis" || repo.updateVis == nil || *repo.updateVis != private {
		t.Fatalf("update = %v / %v", repo.updateSpecies, repo.updateVis)
	}
}

func TestService_Update_NothingToChange(t *testing.T) {
	repo := newFakeRepository()

	if _, err := newTestService(repo).Update(context.Background(), "alice", "public", Changes{}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if repo.updated {
		t.Fatal("an empty change must not write")
	}
}

func TestService_Update_Errors(t *testing.T) {
	everyone := Visibility("everyone")
	tests := []struct {
		name    string
		user    string
		changes Changes
		want    error
	}{
		{"someone else's", "bob", Changes{Visibility: ptr(VisibilityPrivate)}, ErrNotFound},
		{"unknown visibility", "alice", Changes{Visibility: &everyone}, ErrInvalidVisibility},
		{"unknown species", "alice", Changes{Species: &SpeciesRef{ID: "nope"}}, ErrSpeciesNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()

			_, err := newTestService(repo).Update(context.Background(), tt.user, "public", tt.changes)

			if !errors.Is(err, tt.want) || repo.updated {
				t.Fatalf("Update() error = %v (updated %v), want %v and no write", err, repo.updated, tt.want)
			}
		})
	}
}

func TestService_Delete(t *testing.T) {
	repo := newFakeRepository()
	if err := newTestService(repo).Delete(context.Background(), "bob", "public"); !errors.Is(err, ErrNotFound) || repo.deleted != "" {
		t.Fatalf("Delete(bob) error = %v, deleted %q, want %v and nothing deleted", err, repo.deleted, ErrNotFound)
	}
	if err := newTestService(repo).Delete(context.Background(), "alice", "public"); err != nil || repo.deleted != "public" {
		t.Fatalf("Delete(alice) error = %v, deleted %q", err, repo.deleted)
	}
}

func TestService_Create_TrailSession(t *testing.T) {
	repo := newFakeRepository()
	in := validInput()
	in.TrailSessionID = ptr("hike")

	if _, err := newTestService(repo).Create(context.Background(), in); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if repo.created.TrailSessionID == nil || *repo.created.TrailSessionID != "hike" {
		t.Fatalf("trail session = %v, want hike", repo.created.TrailSessionID)
	}

	repo = newFakeRepository()
	repo.sessionOwned = false
	if _, err := newTestService(repo).Create(context.Background(), in); !errors.Is(err, ErrTrailSessionNotFound) || repo.created != nil {
		t.Fatalf("Create() error = %v, want ErrTrailSessionNotFound", err)
	}
}
