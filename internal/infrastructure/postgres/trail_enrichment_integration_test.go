//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/trail"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/testutil"
)

func confirmedPhotoOf(t *testing.T, pool *pgxpool.Pool, userID string) string {
	t.Helper()

	id := testutil.SeedPhoto(t, pool, userID)
	if _, err := pool.Exec(context.Background(), `UPDATE photos SET confirmed_at = now() WHERE id = $1`, id); err != nil {
		t.Fatalf("confirm photo: %v", err)
	}
	return id
}

func newEnrichedTrail(userID string) trail.Trail {
	return trail.Trail{
		UserID:         &userID,
		Name:           "Tour du Semnoz",
		Difficulty:     trail.DifficultyModerate,
		DistanceMeters: 11200,
		Path:           []trail.Coordinate{{Longitude: 6.03, Latitude: 45.75}, {Longitude: 6.05, Latitude: 45.77}},
		IsPublished:    true,
	}
}

func TestTrailRepository_LocationCoverAndCreator(t *testing.T) {
	pool := testutil.NewPool(t)
	repo := postgres.NewTrailRepository(pool)
	ctx := context.Background()
	userID := testutil.CreateUser(t, pool)
	if _, err := pool.Exec(ctx, `UPDATE users SET username = 'camille', avatar_url = 'https://cdn.test/a.png' WHERE id = $1`, userID); err != nil {
		t.Fatalf("set username: %v", err)
	}
	cover := confirmedPhotoOf(t, pool, userID)
	location := "Semnoz"
	in := newEnrichedTrail(userID)
	in.Location = &location
	in.Cover = &trail.Photo{ID: cover}

	created, err := repo.Create(ctx, in)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if created.Location == nil || *created.Location != "Semnoz" {
		t.Fatalf("location = %v", created.Location)
	}
	if created.Cover == nil || created.Cover.ID != cover || created.Cover.StorageKey == "" {
		t.Fatalf("cover = %+v, want its ID and storage key", created.Cover)
	}
	if created.Creator == nil || created.Creator.ID != userID || created.Creator.DisplayName == nil || *created.Creator.DisplayName != "camille" {
		t.Fatalf("creator = %+v, want the username when no display name is set", created.Creator)
	}
	if created.Creator.AvatarURL == nil || *created.Creator.AvatarURL != "https://cdn.test/a.png" {
		t.Fatalf("avatar = %v", created.Creator.AvatarURL)
	}

	if _, err := pool.Exec(ctx, `UPDATE users SET display_name = 'Camille R.' WHERE id = $1`, userID); err != nil {
		t.Fatalf("set display name: %v", err)
	}
	listed, err := repo.ListByUserID(ctx, userID, true)
	if err != nil || len(listed) != 1 || *listed[0].Creator.DisplayName != "Camille R." || listed[0].Cover == nil {
		t.Fatalf("ListByUserID() = %+v, %v, want the display name first and the cover", listed, err)
	}

	// Deleting the photo only removes it from the trail.
	if _, err := pool.Exec(ctx, `DELETE FROM photos WHERE id = $1`, cover); err != nil {
		t.Fatalf("delete photo: %v", err)
	}
	got, err := repo.GetByID(ctx, created.ID)
	if err != nil || got.Cover != nil {
		t.Fatalf("GetByID() after photo deletion = %+v, %v, want no cover", got.Cover, err)
	}
}

func TestTrailRepository_PhotoUsable(t *testing.T) {
	pool := testutil.NewPool(t)
	repo := postgres.NewTrailRepository(pool)
	ctx := context.Background()
	alice := testutil.CreateUser(t, pool)
	bob := testutil.CreateUser(t, pool)
	pending := testutil.SeedPhoto(t, pool, alice)
	confirmed := confirmedPhotoOf(t, pool, alice)

	for _, tt := range []struct {
		photo, user string
		want        bool
	}{
		{confirmed, alice, true},
		{confirmed, bob, false},
		{pending, alice, false},
		{"00000000-0000-0000-0000-000000000000", alice, false},
	} {
		if got, err := repo.PhotoUsable(ctx, tt.photo, tt.user); err != nil || got != tt.want {
			t.Errorf("PhotoUsable(%s, %s) = %v, %v, want %v", tt.photo, tt.user, got, err, tt.want)
		}
	}
}

func TestTrailRepository_Waypoints(t *testing.T) {
	pool := testutil.NewPool(t)
	repo := postgres.NewTrailRepository(pool)
	ctx := context.Background()
	userID := testutil.CreateUser(t, pool)
	created, err := repo.Create(ctx, newEnrichedTrail(userID))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	photo := confirmedPhotoOf(t, pool, userID)
	desc := "Vue sur le lac"

	if got, err := repo.ListWaypoints(ctx, created.ID); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("ListWaypoints() on a new trail = %v, %v, want an empty non-nil list", got, err)
	}

	first, err := repo.AddWaypoint(ctx, created.ID, trail.WaypointInput{
		Label: "Belvédère", Description: &desc, Location: trail.Coordinate{Longitude: 6.04, Latitude: 45.76}, PhotoID: &photo,
	})
	if err != nil {
		t.Fatalf("AddWaypoint() error = %v", err)
	}
	second, err := repo.AddWaypoint(ctx, created.ID, trail.WaypointInput{Label: "Sommet", Location: trail.Coordinate{Longitude: 6.05, Latitude: 45.77}})
	if err != nil {
		t.Fatalf("AddWaypoint() error = %v", err)
	}

	if first.Order != 0 || second.Order != 1 {
		t.Fatalf("orders = %d, %d, want 0 then 1", first.Order, second.Order)
	}
	if first.Photo == nil || first.Photo.ID != photo || first.Photo.StorageKey == "" || second.Photo != nil {
		t.Fatalf("photos = %+v / %+v", first.Photo, second.Photo)
	}

	got, err := repo.ListWaypoints(ctx, created.ID)
	if err != nil || len(got) != 2 || got[0].ID != first.ID || got[1].ID != second.ID {
		t.Fatalf("ListWaypoints() = %+v, %v, want both in order", got, err)
	}
	if got[0].Label != "Belvédère" || got[0].Description == nil || *got[0].Description != desc || got[0].Location != (trail.Coordinate{Longitude: 6.04, Latitude: 45.76}) {
		t.Fatalf("first waypoint = %+v", got[0])
	}

	if _, err := repo.AddWaypoint(ctx, "00000000-0000-0000-0000-000000000000", trail.WaypointInput{Label: "x"}); err == nil || errors.Is(err, trail.ErrNotFound) {
		t.Fatalf("AddWaypoint(unknown trail) error = %v, want a validation error", err)
	}
}
