//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/traily-org/server/internal/domain/photo"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/testutil"
)

const testPhotoID = "0b6c3a52-6f0e-4d5b-9a51-2f6f2f7d8c11"

func TestPhotoRepository_CreateGetConfirm(t *testing.T) {
	pool := testutil.NewPool(t)
	repo := postgres.NewPhotoRepository(pool)
	userID := testutil.CreateUser(t, pool)
	ctx := context.Background()
	takenAt := time.Date(2026, 11, 20, 9, 30, 0, 0, time.UTC)

	created, err := repo.Create(ctx, photo.Photo{ID: testPhotoID, UserID: userID, StorageKey: "photos/" + userID + "/" + testPhotoID, TakenAt: &takenAt})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.ID != testPhotoID || created.ConfirmedAt != nil || !created.TakenAt.Equal(takenAt) {
		t.Errorf("Create() = %+v, want client ID kept, taken_at stored, unconfirmed", created)
	}

	confirmedAt := takenAt.Add(time.Hour)
	confirmed, err := repo.MarkConfirmed(ctx, testPhotoID, confirmedAt)
	if err != nil {
		t.Fatalf("MarkConfirmed() error = %v", err)
	}

	got, err := repo.GetByID(ctx, testPhotoID)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if got.ConfirmedAt == nil || !got.ConfirmedAt.Equal(confirmedAt) || !confirmed.ConfirmedAt.Equal(confirmedAt) {
		t.Errorf("GetByID() = %+v, want confirmed at %v", got, confirmedAt)
	}
}

func TestPhotoRepository_GetByID_Unknown_ReturnsErrNotFound(t *testing.T) {
	repo := postgres.NewPhotoRepository(testutil.NewPool(t))

	_, err := repo.GetByID(context.Background(), testPhotoID)

	if !errors.Is(err, photo.ErrNotFound) {
		t.Errorf("error = %v, want photo.ErrNotFound", err)
	}
}
