package trailsession

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/trail"
)

const sessionID = "7b0c5a52-6a53-4b8e-9b59-0d5c5a0c1f11"

var now = time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC)

// fakeRepository keeps what the service asks for.
type fakeRepository struct {
	sessions      map[string]Session
	saved         *Recording
	changes       *Changes
	deleted       string
	limit, offset int
}

func newFakeRepository() *fakeRepository {
	ended := now.Add(-time.Hour)
	return &fakeRepository{sessions: map[string]Session{
		"public":  {ID: "public", UserID: "alice", EndedAt: &ended, Visibility: observation.VisibilityPublic},
		"private": {ID: "private", UserID: "alice", EndedAt: &ended, Visibility: observation.VisibilityPrivate},
		"friends": {ID: "friends", UserID: "alice", EndedAt: &ended, Visibility: observation.VisibilityFriends},
		"ongoing": {ID: "ongoing", UserID: "alice", Visibility: observation.VisibilityPublic},
	}}
}

func (f *fakeRepository) Save(_ context.Context, r Recording) (Session, bool, error) {
	f.saved = &r
	return Session{ID: r.ID, UserID: r.UserID}, true, nil
}

func (f *fakeRepository) GetByID(_ context.Context, id string) (Session, error) {
	s, ok := f.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	return s, nil
}

func (f *fakeRepository) ListByUser(_ context.Context, _ string, limit, offset int) (Page, error) {
	f.limit, f.offset = limit, offset
	return Page{Limit: limit, Offset: offset}, nil
}

func (f *fakeRepository) Update(_ context.Context, id string, changes Changes) (Session, error) {
	f.changes = &changes
	return f.sessions[id], nil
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

func ptr[T any](v T) *T { return &v }

func start() Recording {
	return Recording{ID: sessionID, UserID: "alice", StartedAt: now.Add(-3 * time.Hour)}
}

func finished() Recording {
	r := start()
	r.EndedAt = ptr(now.Add(-time.Minute))
	r.DistanceMeters = ptr(8400.0)
	r.MovingTimeSeconds = ptr(9000)
	return r
}

func TestService_Save_Start(t *testing.T) {
	repo := newFakeRepository()

	if _, created, err := newTestService(repo).Save(context.Background(), start()); err != nil || !created {
		t.Fatalf("Save() = created %v, error %v", created, err)
	}
	if repo.saved == nil || repo.saved.ID != sessionID || repo.saved.EndedAt != nil {
		t.Fatalf("saved = %+v", repo.saved)
	}
}

func TestService_Save_FinishedWithoutPathNorElevation(t *testing.T) {
	repo := newFakeRepository()
	r := finished()
	r.Note = ptr("  ")

	if _, _, err := newTestService(repo).Save(context.Background(), r); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if repo.saved.Visibility != "" || repo.saved.Note != nil || repo.saved.Path != nil {
		t.Fatalf("saved = %+v, want no visibility, no note, no path", repo.saved)
	}
}

func TestService_Save_CleansTheInput(t *testing.T) {
	repo := newFakeRepository()
	r := finished()
	r.ID = strings.ToUpper(sessionID)
	r.Note = ptr(" Belle vue \n")
	r.Visibility = observation.VisibilityPublic

	if _, _, err := newTestService(repo).Save(context.Background(), r); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if repo.saved.ID != sessionID || *repo.saved.Note != "Belle vue" || repo.saved.Visibility != observation.VisibilityPublic {
		t.Fatalf("saved = %+v", repo.saved)
	}
}

func TestService_Save_AcceptsAPhoneClockSlightlyAhead(t *testing.T) {
	r := start()
	r.StartedAt = now.Add(4 * time.Minute)

	if _, _, err := newTestService(newFakeRepository()).Save(context.Background(), r); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
}

func TestService_Save_Rejects(t *testing.T) {
	line := []trail.Coordinate{{Longitude: 6.1, Latitude: 45.9}, {Longitude: 6.2, Latitude: 45.8}}
	tests := map[string]struct {
		recording Recording
		change    func(*Recording)
		want      error
	}{
		"id not a uuid":          {start(), func(r *Recording) { r.ID = "hike" }, ErrInvalidID},
		"id not a v4":            {start(), func(r *Recording) { r.ID = "7b0c5a52-6a53-1b8e-9b59-0d5c5a0c1f11" }, ErrInvalidID},
		"start in the future":    {start(), func(r *Recording) { r.StartedAt = now.Add(time.Hour) }, ErrStartedInFuture},
		"path before the end":    {start(), func(r *Recording) { r.Path = line }, ErrResultsBeforeEnd},
		"public before the end":  {start(), func(r *Recording) { r.Visibility = observation.VisibilityPublic }, ErrResultsBeforeEnd},
		"end in the future":      {finished(), func(r *Recording) { r.EndedAt = ptr(now.Add(time.Hour)) }, ErrEndedInFuture},
		"end before the start":   {finished(), func(r *Recording) { r.EndedAt = ptr(now.Add(-4 * time.Hour)) }, ErrEndsBeforeStart},
		"no distance":            {finished(), func(r *Recording) { r.DistanceMeters = nil }, ErrMissingResults},
		"no moving time":         {finished(), func(r *Recording) { r.MovingTimeSeconds = nil }, ErrMissingResults},
		"negative distance":      {finished(), func(r *Recording) { r.DistanceMeters = ptr(-1.0) }, ErrInvalidDistance},
		"infinite distance":      {finished(), func(r *Recording) { r.DistanceMeters = ptr(math.Inf(1)) }, ErrInvalidDistance},
		"negative moving time":   {finished(), func(r *Recording) { r.MovingTimeSeconds = ptr(-1) }, ErrInvalidMovingTime},
		"moving time too big":    {finished(), func(r *Recording) { r.MovingTimeSeconds = ptr(math.MaxInt32 + 1) }, ErrInvalidMovingTime},
		"negative gain":          {finished(), func(r *Recording) { r.ElevationGainMeters = ptr(-1.0) }, ErrInvalidElevation},
		"negative loss":          {finished(), func(r *Recording) { r.ElevationLossMeters = ptr(-1.0) }, ErrInvalidElevation},
		"unknown visibility":     {finished(), func(r *Recording) { r.Visibility = "everyone" }, ErrInvalidVisibility},
		"note too long":          {finished(), func(r *Recording) { r.Note = ptr(strings.Repeat("é", 501)) }, ErrNoteTooLong},
		"path of a single point": {finished(), func(r *Recording) { r.Path = line[:1] }, ErrPathTooShort},
		"position out of range": {finished(), func(r *Recording) {
			r.Path = []trail.Coordinate{line[0], {Longitude: 181, Latitude: 45}}
		}, ErrInvalidCoordinate},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			repo := newFakeRepository()
			tt.change(&tt.recording)

			_, _, err := newTestService(repo).Save(context.Background(), tt.recording)

			if !errors.Is(err, tt.want) {
				t.Fatalf("Save() error = %v, want %v", err, tt.want)
			}
			if repo.saved != nil {
				t.Fatal("an invalid recording was saved")
			}
		})
	}
}

func TestService_Get_Visibility(t *testing.T) {
	tests := []struct {
		viewer, id string
		visible    bool
	}{
		{"alice", "private", true},
		{"alice", "ongoing", true},
		{"bob", "public", true},
		{"bob", "private", false},
		{"bob", "friends", false},
		{"bob", "ongoing", false},
		{"alice", "unknown", false},
	}
	for _, tt := range tests {
		t.Run(tt.viewer+" sees "+tt.id, func(t *testing.T) {
			_, err := newTestService(newFakeRepository()).Get(context.Background(), tt.viewer, tt.id)

			if tt.visible && err != nil {
				t.Fatalf("Get() error = %v", err)
			}
			if !tt.visible && !errors.Is(err, ErrNotFound) {
				t.Fatalf("Get() error = %v, want ErrNotFound", err)
			}
		})
	}
}

func TestService_ListMine_BoundsThePage(t *testing.T) {
	for name, tt := range map[string]struct{ limit, offset, wantLimit, wantOffset int }{
		"defaults":  {0, 0, DefaultLimit, 0},
		"too large": {1000, 40, MaxLimit, 40},
		"negative":  {-1, -5, DefaultLimit, 0},
		"in range":  {50, 10, 50, 10},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFakeRepository()
			if _, err := newTestService(repo).ListMine(context.Background(), "alice", tt.limit, tt.offset); err != nil {
				t.Fatalf("ListMine() error = %v", err)
			}
			if repo.limit != tt.wantLimit || repo.offset != tt.wantOffset {
				t.Fatalf("limit, offset = %d, %d, want %d, %d", repo.limit, repo.offset, tt.wantLimit, tt.wantOffset)
			}
		})
	}
}

func TestService_Update(t *testing.T) {
	ctx := context.Background()

	t.Run("by the owner", func(t *testing.T) {
		repo := newFakeRepository()
		if _, err := newTestService(repo).Update(ctx, "alice", "private", Changes{Note: ptr("  ")}); err != nil {
			t.Fatalf("Update() error = %v", err)
		}
		if repo.changes == nil || *repo.changes.Note != "" || repo.changes.Visibility != nil {
			t.Fatalf("changes = %+v, want an empty note", repo.changes)
		}
	})
	t.Run("without any change", func(t *testing.T) {
		repo := newFakeRepository()
		if s, err := newTestService(repo).Update(ctx, "alice", "private", Changes{}); err != nil || s.ID != "private" || repo.changes != nil {
			t.Fatalf("Update() = %+v, %v, changes %+v", s, err, repo.changes)
		}
	})
	for name, tt := range map[string]struct {
		user    string
		changes Changes
		want    error
	}{
		"by someone else":    {"bob", Changes{Note: ptr("x")}, ErrNotFound},
		"unknown visibility": {"alice", Changes{Visibility: ptr(observation.Visibility("all"))}, ErrInvalidVisibility},
		"note too long":      {"alice", Changes{Note: ptr(strings.Repeat("a", 501))}, ErrNoteTooLong},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFakeRepository()
			_, err := newTestService(repo).Update(ctx, tt.user, "public", tt.changes)
			if !errors.Is(err, tt.want) || repo.changes != nil {
				t.Fatalf("Update() error = %v, want %v and no change", err, tt.want)
			}
		})
	}
}

func TestService_Delete_OwnerOnly(t *testing.T) {
	repo := newFakeRepository()
	s := newTestService(repo)

	if err := s.Delete(context.Background(), "bob", "public"); !errors.Is(err, ErrNotFound) || repo.deleted != "" {
		t.Fatalf("Delete() by bob = %v, deleted %q", err, repo.deleted)
	}
	if err := s.Delete(context.Background(), "alice", "public"); err != nil || repo.deleted != "public" {
		t.Fatalf("Delete() by alice = %v, deleted %q", err, repo.deleted)
	}
}
