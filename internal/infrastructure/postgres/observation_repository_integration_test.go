//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/species"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/testutil"
)

type observationFixture struct {
	repo    *postgres.ObservationRepository
	pool    *pgxpool.Pool
	alice   string
	bob     string
	bellis  string
	marmota string
}

func newObservationFixture(t *testing.T) observationFixture {
	t.Helper()

	pool := testutil.NewPool(t)
	return observationFixture{
		repo:    postgres.NewObservationRepository(pool),
		pool:    pool,
		alice:   testutil.CreateUser(t, pool),
		bob:     testutil.CreateUser(t, pool),
		bellis:  insertSpecies(t, pool, "Bellis perennis", "Pâquerette", "flora"),
		marmota: insertSpecies(t, pool, "Marmota marmota", "Marmotte", "fauna"),
	}
}

// confirmedPhoto stores a confirmed photo of userID and returns its ID.
func (f observationFixture) confirmedPhoto(t *testing.T, userID string) string {
	t.Helper()

	id := testutil.SeedPhoto(t, f.pool, userID)
	if _, err := f.pool.Exec(context.Background(), `UPDATE photos SET confirmed_at = now() WHERE id = $1`, id); err != nil {
		t.Fatalf("confirm photo: %v", err)
	}
	return id
}

func (f observationFixture) create(t *testing.T, userID, speciesID string, observedAt time.Time) observation.Observation {
	t.Helper()

	photo := f.confirmedPhoto(t, userID)
	var sid *string
	if speciesID != "" {
		sid = &speciesID
	}
	o, err := f.repo.Create(context.Background(), observation.NewObservation{
		CreateInput: observation.CreateInput{
			UserID:     userID,
			PhotoID:    photo,
			Location:   observation.Coordinate{Longitude: 6.1294, Latitude: 45.8992},
			ObservedAt: &observedAt,
			Visibility: observation.VisibilityPublic,
		},
		SpeciesID: sid,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	return o
}

func TestObservationRepository_CreateThenGet(t *testing.T) {
	f := newObservationFixture(t)
	ctx := context.Background()
	photo := f.confirmedPhoto(t, f.alice)
	altitude, confidence := 1820.5, 0.93
	observedAt := time.Date(2026, 11, 30, 9, 15, 0, 0, time.UTC)

	created, err := f.repo.Create(ctx, observation.NewObservation{
		CreateInput: observation.CreateInput{
			UserID:         f.alice,
			PhotoID:        photo,
			Location:       observation.Coordinate{Longitude: 6.1294, Latitude: 45.8992},
			AltitudeMeters: &altitude,
			Confidence:     &confidence,
			ObservedAt:     &observedAt,
			Visibility:     observation.VisibilityPrivate,
		},
		SpeciesID: &f.bellis,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	got, err := f.repo.GetByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if got.UserID != f.alice || got.PhotoID == nil || *got.PhotoID != photo {
		t.Fatalf("GetByID() = %+v", got)
	}
	if got.Species == nil || got.Species.ScientificName != "Bellis perennis" || got.Species.Category != species.CategoryFlora {
		t.Fatalf("species = %+v", got.Species)
	}
	if got.Location != (observation.Coordinate{Longitude: 6.1294, Latitude: 45.8992}) {
		t.Fatalf("location = %+v", got.Location)
	}
	if got.AltitudeMeters == nil || *got.AltitudeMeters != altitude || got.Confidence == nil || *got.Confidence != confidence {
		t.Fatalf("altitude = %v, confidence = %v", got.AltitudeMeters, got.Confidence)
	}
	if got.Visibility != observation.VisibilityPrivate || got.ValidationStatus != observation.StatusPending || !got.ObservedAt.Equal(observedAt) {
		t.Fatalf("visibility = %q, status = %q, observed = %v", got.Visibility, got.ValidationStatus, got.ObservedAt)
	}
}

func TestObservationRepository_Create_OnePerPhoto(t *testing.T) {
	f := newObservationFixture(t)
	ctx := context.Background()
	photo := f.confirmedPhoto(t, f.alice)
	now := time.Now()
	in := observation.NewObservation{CreateInput: observation.CreateInput{
		UserID: f.alice, PhotoID: photo, Location: observation.Coordinate{Longitude: 6, Latitude: 45},
		ObservedAt: &now, Visibility: observation.VisibilityPublic,
	}}

	if _, err := f.repo.Create(ctx, in); err != nil {
		t.Fatalf("first Create() error = %v", err)
	}
	if _, err := f.repo.Create(ctx, in); !errors.Is(err, observation.ErrPhotoAlreadyObserved) {
		t.Fatalf("second Create() error = %v, want %v", err, observation.ErrPhotoAlreadyObserved)
	}
}

func TestObservationRepository_Lookups(t *testing.T) {
	f := newObservationFixture(t)
	ctx := context.Background()
	unconfirmed := testutil.SeedPhoto(t, f.pool, f.alice)
	confirmed := f.confirmedPhoto(t, f.alice)

	if owner, ok, err := f.repo.PhotoOwner(ctx, unconfirmed); err != nil || owner != f.alice || ok {
		t.Errorf("PhotoOwner(unconfirmed) = %q, %v, %v", owner, ok, err)
	}
	if owner, ok, err := f.repo.PhotoOwner(ctx, confirmed); err != nil || owner != f.alice || !ok {
		t.Errorf("PhotoOwner(confirmed) = %q, %v, %v", owner, ok, err)
	}
	if _, _, err := f.repo.PhotoOwner(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, observation.ErrPhotoNotFound) {
		t.Errorf("PhotoOwner(missing) error = %v", err)
	}

	if id, err := f.repo.ResolveSpecies(ctx, observation.SpeciesRef{ScientificName: "bellis PERENNIS"}); err != nil || id != f.bellis {
		t.Errorf("ResolveSpecies(name, any case) = %q, %v", id, err)
	}
	if id, err := f.repo.ResolveSpecies(ctx, observation.SpeciesRef{ID: f.marmota}); err != nil || id != f.marmota {
		t.Errorf("ResolveSpecies(id) = %q, %v", id, err)
	}
	if _, err := f.repo.ResolveSpecies(ctx, observation.SpeciesRef{ScientificName: "Licornus magicus"}); !errors.Is(err, observation.ErrSpeciesNotFound) {
		t.Errorf("ResolveSpecies(unknown) error = %v", err)
	}

	var published, draft string
	for name, isPublished := range map[string]bool{"published": true, "draft": false} {
		var id string
		err := f.pool.QueryRow(ctx, `
			INSERT INTO trails (user_id, name, distance_meters, elevation_gain_meters, elevation_loss_meters, path, is_published)
			VALUES ($1, $2, 1, 0, 0, ST_GeomFromText('LINESTRING(6 45, 6.1 45.1)', 4326), $3)
			RETURNING id::text`, f.bob, name, isPublished).Scan(&id)
		if err != nil {
			t.Fatalf("insert trail: %v", err)
		}
		if isPublished {
			published = id
		} else {
			draft = id
		}
	}
	for _, tt := range []struct {
		trail, user string
		want        bool
	}{
		{published, f.alice, true},
		{draft, f.alice, false},
		{draft, f.bob, true},
		{"00000000-0000-0000-0000-000000000000", f.alice, false},
	} {
		if got, err := f.repo.TrailVisible(ctx, tt.trail, tt.user); err != nil || got != tt.want {
			t.Errorf("TrailVisible(%s, %s) = %v, %v, want %v", tt.trail, tt.user, got, err, tt.want)
		}
	}
}

func TestObservationRepository_ListByUser(t *testing.T) {
	f := newObservationFixture(t)
	ctx := context.Background()
	day := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	first := f.create(t, f.alice, f.bellis, day)
	second := f.create(t, f.alice, f.marmota, day.Add(24*time.Hour))
	third := f.create(t, f.alice, "", day.Add(48*time.Hour))
	f.create(t, f.bob, f.bellis, day)
	flora := species.CategoryFlora

	tests := []struct {
		name      string
		filter    observation.Filter
		wantIDs   []string
		wantTotal int
	}{
		{"all, most recent first", observation.Filter{Limit: 10}, []string{third.ID, second.ID, first.ID}, 3},
		{"flora only", observation.Filter{Category: &flora, Limit: 10}, []string{first.ID}, 1},
		{"page", observation.Filter{Limit: 1, Offset: 1}, []string{second.ID}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page, err := f.repo.ListByUser(ctx, f.alice, tt.filter)
			if err != nil {
				t.Fatalf("ListByUser() error = %v", err)
			}
			var ids []string
			for _, o := range page.Items {
				ids = append(ids, o.ID)
			}
			if page.Total != tt.wantTotal || len(ids) != len(tt.wantIDs) {
				t.Fatalf("ListByUser() = %v (total %d), want %v (total %d)", ids, page.Total, tt.wantIDs, tt.wantTotal)
			}
			for i := range ids {
				if ids[i] != tt.wantIDs[i] {
					t.Fatalf("ListByUser() = %v, want %v", ids, tt.wantIDs)
				}
			}
		})
	}
}

func TestObservationRepository_UpdateAndDelete(t *testing.T) {
	f := newObservationFixture(t)
	ctx := context.Background()
	o := f.create(t, f.alice, f.bellis, time.Now())
	if _, err := f.pool.Exec(ctx, `UPDATE observations SET validation_status = 'validated' WHERE id = $1`, o.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}

	private := observation.VisibilityPrivate
	got, err := f.repo.Update(ctx, o.ID, nil, &private)
	if err != nil || got.Visibility != private || got.ValidationStatus != observation.StatusValidated {
		t.Fatalf("Update(visibility) = %+v, %v, want private and still validated", got, err)
	}

	got, err = f.repo.Update(ctx, o.ID, &f.marmota, nil)
	if err != nil || got.Species == nil || got.Species.ID != f.marmota || got.ValidationStatus != observation.StatusPending || got.Visibility != private {
		t.Fatalf("Update(species) = %+v, %v, want marmota, pending again, still private", got, err)
	}

	if _, err := f.pool.Exec(ctx, `UPDATE observations SET validation_status = 'validated' WHERE id = $1`, o.ID); err != nil {
		t.Fatalf("validate: %v", err)
	}
	got, err = f.repo.Update(ctx, o.ID, &f.marmota, nil)
	if err != nil || got.ValidationStatus != observation.StatusValidated {
		t.Fatalf("Update(same species) = %+v, %v, want still validated", got, err)
	}

	if _, err := f.repo.Update(ctx, "00000000-0000-0000-0000-000000000000", nil, &private); !errors.Is(err, observation.ErrNotFound) {
		t.Fatalf("Update(missing) error = %v", err)
	}

	if err := f.repo.Delete(ctx, o.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := f.repo.GetByID(ctx, o.ID); !errors.Is(err, observation.ErrNotFound) {
		t.Fatalf("GetByID() after Delete error = %v", err)
	}
	var photos int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM photos WHERE id = $1`, *o.PhotoID).Scan(&photos); err != nil || photos != 1 {
		t.Fatalf("photo kept = %d (err %v), want the photo kept", photos, err)
	}
}
