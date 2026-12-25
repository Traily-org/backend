//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/trail"
	"github.com/traily-org/server/internal/domain/trailsession"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/testutil"
)

type trailSessionFixture struct {
	repo       *postgres.TrailSessionRepository
	pool       *pgxpool.Pool
	alice, bob string
}

func newTrailSessionFixture(t *testing.T) trailSessionFixture {
	t.Helper()

	pool := testutil.NewPool(t)
	return trailSessionFixture{
		repo:  postgres.NewTrailSessionRepository(pool),
		pool:  pool,
		alice: testutil.CreateUser(t, pool),
		bob:   testutil.CreateUser(t, pool),
	}
}

func (f trailSessionFixture) save(t *testing.T, r trailsession.Recording) (trailsession.Session, bool) {
	t.Helper()

	s, created, err := f.repo.Save(context.Background(), r)
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	return s, created
}

func (f trailSessionFixture) insertTrail(t *testing.T, ownerID string, published bool) string {
	t.Helper()

	var id string
	err := f.pool.QueryRow(context.Background(), `
		INSERT INTO trails (user_id, name, distance_meters, elevation_gain_meters, elevation_loss_meters, path, is_published)
		VALUES ($1, 'loop', 1, 0, 0, ST_GeomFromText('LINESTRING(6 45, 6.1 45.1)', 4326), $2)
		RETURNING id::text`, ownerID, published).Scan(&id)
	if err != nil {
		t.Fatalf("insert trail: %v", err)
	}
	return id
}

var hikeStart = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)

func startOf(userID string) trailsession.Recording {
	return trailsession.Recording{ID: uuid.NewString(), UserID: userID, StartedAt: hikeStart}
}

// endOf completes r with results and a path of two points.
func endOf(r trailsession.Recording) trailsession.Recording {
	ended, distance, moving, gain, loss := hikeStart.Add(3*time.Hour), 8400.5, 9000, 420.0, 415.5
	r.EndedAt = &ended
	r.DistanceMeters, r.MovingTimeSeconds = &distance, &moving
	r.ElevationGainMeters, r.ElevationLossMeters = &gain, &loss
	r.Path = []trail.Coordinate{{Longitude: 6.1294, Latitude: 45.8992}, {Longitude: 6.1301, Latitude: 45.9004}}
	return r
}

func TestTrailSessionRepository_StartThenEnd(t *testing.T) {
	f := newTrailSessionFixture(t)
	start := startOf(f.alice)
	trailID := f.insertTrail(t, f.bob, true)
	start.TrailID = &trailID

	s, created := f.save(t, start)
	if !created || s.Status() != trailsession.StatusInProgress || s.Visibility != observation.VisibilityPrivate || s.DistanceMeters != nil {
		t.Fatalf("started = %+v, created %v", s, created)
	}
	if _, created = f.save(t, start); created {
		t.Fatal("the start sent again created the session twice")
	}

	end := endOf(start)
	end.TrailID = nil
	note := "Belle vue"
	end.Note = &note
	s, created = f.save(t, end)
	if created || s.Status() != trailsession.StatusFinished || s.Path != nil {
		t.Fatalf("ended = %+v, created %v, want an update answered without the path", s, created)
	}

	got, err := f.repo.GetByID(context.Background(), start.ID)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if got.TrailID == nil || *got.TrailID != trailID {
		t.Fatalf("trail = %v, want the one given at the start", got.TrailID)
	}
	if *got.DistanceMeters != 8400.5 || *got.MovingTimeSeconds != 9000 || *got.ElevationGainMeters != 420 || *got.ElevationLossMeters != 415.5 || *got.Note != note {
		t.Fatalf("results = %+v", got)
	}
	if !got.StartedAt.Equal(hikeStart) || !got.EndedAt.Equal(*end.EndedAt) {
		t.Fatalf("dates = %v, %v", got.StartedAt, got.EndedAt)
	}
	if len(got.Path) != 2 || got.Path[0] != end.Path[0] || got.Path[1] != end.Path[1] {
		t.Fatalf("path = %+v", got.Path)
	}
}

func TestTrailSessionRepository_Save_FinishedSessionIsLeftAsItIs(t *testing.T) {
	f := newTrailSessionFixture(t)
	ctx := context.Background()
	end := endOf(startOf(f.alice))
	end.Visibility = observation.VisibilityPublic
	if _, created := f.save(t, end); !created {
		t.Fatal("an end whose start was lost must create the session")
	}
	private := observation.VisibilityPrivate
	if _, err := f.repo.Update(ctx, end.ID, trailsession.Changes{Visibility: &private}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	late := trailsession.Recording{ID: end.ID, UserID: f.alice, StartedAt: hikeStart}
	for name, r := range map[string]trailsession.Recording{"the end again": end, "a late start": late} {
		if s, created := f.save(t, r); created || s.Status() != trailsession.StatusFinished || s.Visibility != private {
			t.Fatalf("%s: %+v, created %v", name, s, created)
		}
	}
	if got, err := f.repo.GetByID(ctx, end.ID); err != nil || len(got.Path) != 2 {
		t.Fatalf("GetByID() = %+v, %v, want the path kept", got, err)
	}
}

func TestTrailSessionRepository_Save_KeepsWhatWasChangedDuringTheHike(t *testing.T) {
	f := newTrailSessionFixture(t)
	start := startOf(f.alice)
	f.save(t, start)
	note, public := "Départ au soleil", observation.VisibilityPublic
	if _, err := f.repo.Update(context.Background(), start.ID, trailsession.Changes{Note: &note, Visibility: &public}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	if s, _ := f.save(t, endOf(start)); s.Note == nil || *s.Note != note || s.Visibility != public {
		t.Fatalf("ended = %+v, want the note and the visibility kept", s)
	}
}

func TestTrailSessionRepository_Save_IDOfSomeoneElse(t *testing.T) {
	f := newTrailSessionFixture(t)
	start := startOf(f.alice)
	f.save(t, start)
	stolen := endOf(start)
	stolen.UserID = f.bob

	if _, _, err := f.repo.Save(context.Background(), stolen); !errors.Is(err, trailsession.ErrIDTaken) {
		t.Fatalf("Save() error = %v, want ErrIDTaken", err)
	}
	if got, err := f.repo.GetByID(context.Background(), start.ID); err != nil || got.UserID != f.alice || got.EndedAt != nil {
		t.Fatalf("GetByID() = %+v, %v, want alice's session untouched", got, err)
	}
}

func TestTrailSessionRepository_Save_LeavesOutATrailTheUserCannotSee(t *testing.T) {
	f := newTrailSessionFixture(t)
	draft, gone := f.insertTrail(t, f.bob, false), uuid.NewString()
	for name, id := range map[string]string{"someone's draft": draft, "a deleted trail": gone} {
		r := endOf(startOf(f.alice))
		r.TrailID = &id
		if s, created := f.save(t, r); !created || s.TrailID != nil {
			t.Fatalf("%s: %+v, created %v, want the hike saved without a trail", name, s, created)
		}
	}
	own := startOf(f.bob)
	own.TrailID = &draft
	if s, _ := f.save(t, own); s.TrailID == nil {
		t.Fatal("the author's own draft was left out")
	}
}

func TestTrailSessionRepository_Save_SentTwiceAtOnce(t *testing.T) {
	f := newTrailSessionFixture(t)
	end := endOf(startOf(f.alice))

	const senders = 8
	var (
		wg       sync.WaitGroup
		creation = make(chan bool, senders)
		errs     = make(chan error, senders)
	)
	for range senders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, created, err := f.repo.Save(context.Background(), end)
			creation <- created
			errs <- err
		}()
	}
	wg.Wait()
	close(creation)
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("Save() error = %v", err)
		}
	}
	count := 0
	for created := range creation {
		if created {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("session created %d times, want once", count)
	}
}

func TestTrailSessionRepository_ListByUser(t *testing.T) {
	f := newTrailSessionFixture(t)
	var ids []string
	for i := range 3 {
		r := startOf(f.alice)
		r.StartedAt = hikeStart.Add(time.Duration(-i) * 24 * time.Hour)
		if i == 0 {
			r = endOf(r)
		}
		f.save(t, r)
		ids = append(ids, r.ID)
	}
	f.save(t, startOf(f.bob))

	page, err := f.repo.ListByUser(context.Background(), f.alice, 2, 0)
	if err != nil {
		t.Fatalf("ListByUser() error = %v", err)
	}
	if page.Total != 3 || len(page.Items) != 2 || page.Items[0].ID != ids[0] || page.Items[1].ID != ids[1] || page.Items[0].Path != nil {
		t.Fatalf("first page = %+v", page)
	}
	page, err = f.repo.ListByUser(context.Background(), f.alice, 2, 2)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != ids[2] {
		t.Fatalf("second page = %+v, %v", page, err)
	}
}

func TestTrailSessionRepository_Update_EmptyNoteRemovesIt(t *testing.T) {
	f := newTrailSessionFixture(t)
	r := endOf(startOf(f.alice))
	note, empty := "x", ""
	r.Note = &note
	f.save(t, r)

	s, err := f.repo.Update(context.Background(), r.ID, trailsession.Changes{Note: &empty})
	if err != nil || s.Note != nil || s.Visibility != observation.VisibilityPrivate {
		t.Fatalf("Update() = %+v, %v", s, err)
	}
	if _, err := f.repo.Update(context.Background(), uuid.NewString(), trailsession.Changes{Note: &note}); !errors.Is(err, trailsession.ErrNotFound) {
		t.Fatalf("Update() of an unknown session = %v, want ErrNotFound", err)
	}
}

func TestTrailSessionRepository_Delete_KeepsTheObservations(t *testing.T) {
	f := newTrailSessionFixture(t)
	o := newObservationFixtureOn(t, f.pool, f.alice)
	ctx := context.Background()
	r := startOf(f.alice)
	f.save(t, r)

	for user, want := range map[string]bool{f.alice: true, f.bob: false} {
		if owned, err := o.repo.OwnsTrailSession(ctx, r.ID, user); err != nil || owned != want {
			t.Fatalf("OwnsTrailSession() = %v, %v, want %v", owned, err, want)
		}
	}
	created, err := o.repo.Create(ctx, observation.NewObservation{CreateInput: observation.CreateInput{
		UserID: f.alice, PhotoID: o.confirmedPhoto(t, f.alice), Location: observation.Coordinate{Longitude: 6, Latitude: 45},
		ObservedAt: &hikeStart, Visibility: observation.VisibilityPublic, TrailSessionID: &r.ID,
	}})
	if err != nil || created.TrailSessionID == nil || *created.TrailSessionID != r.ID {
		t.Fatalf("Create() = %+v, %v, want the session linked", created, err)
	}

	if err := f.repo.Delete(ctx, r.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := f.repo.GetByID(ctx, r.ID); !errors.Is(err, trailsession.ErrNotFound) {
		t.Fatalf("GetByID() after Delete = %v, want ErrNotFound", err)
	}
	if got, err := o.repo.GetByID(ctx, created.ID); err != nil || got.TrailSessionID != nil {
		t.Fatalf("observation = %+v, %v, want it kept and detached", got, err)
	}
}

// newObservationFixtureOn is an observationFixture on an existing database.
func newObservationFixtureOn(t *testing.T, pool *pgxpool.Pool, alice string) observationFixture {
	t.Helper()
	return observationFixture{repo: postgres.NewObservationRepository(pool), pool: pool, alice: alice}
}
