package photo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

var purgeNow = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

func photoAt(id string, createdAt time.Time, confirmed bool) Photo {
	p := Photo{
		ID:         id,
		UserID:     "user-1",
		StorageKey: "photos/user-1/" + id + ".jpg",
		CreatedAt:  createdAt,
	}
	if confirmed {
		at := createdAt.Add(time.Minute)
		p.ConfirmedAt = &at
	}
	return p
}

func TestService_Purge(t *testing.T) {
	stalePending := photoAt("stale-pending", purgeNow.Add(-PendingTTL-time.Minute), false)
	staleNeverUploaded := photoAt("stale-never-uploaded", purgeNow.Add(-48*time.Hour), false)
	recentPending := photoAt("recent-pending", purgeNow.Add(-PendingTTL+time.Minute), false)
	oldConfirmed := photoAt("old-confirmed", purgeNow.Add(-365*24*time.Hour), true)

	repo := newFakeRepository(stalePending, staleNeverUploaded, recentPending, oldConfirmed)
	storage := &fakeStorage{objects: map[string]Object{
		stalePending.StorageKey:              {},
		recentPending.StorageKey:             {},
		oldConfirmed.StorageKey:              {},
		"photos/deleted-user/a.jpg":          {},
		"photos/deleted-user/b.png":          {},
		"photos/deleted-user/c.webp":         {},
		"avatars/user-1/not-a-photo-key.png": {},
		"photos/restored/just-written.jpg":   {},
	}}
	storage.modified = map[string]time.Time{
		"photos/restored/just-written.jpg": purgeNow.Add(-OrphanGrace + time.Minute),
	}

	report, err := NewService(repo, storage).Purge(context.Background(), purgeNow)
	if err != nil {
		t.Fatalf("Purge() error = %v", err)
	}

	if report.Pending != 2 || report.Orphans != 3 {
		t.Fatalf("Purge() = %+v, want 2 pending photos and 3 orphans", report)
	}
	for _, id := range []string{"stale-pending", "stale-never-uploaded"} {
		if _, kept := repo.photos[id]; kept {
			t.Errorf("photo %s was kept, want it deleted", id)
		}
	}
	for _, id := range []string{"recent-pending", "old-confirmed"} {
		if _, kept := repo.photos[id]; !kept {
			t.Errorf("photo %s was deleted, want it kept", id)
		}
	}

	var remaining []string
	for key := range storage.objects {
		remaining = append(remaining, key)
	}
	slices.Sort(remaining)
	want := []string{"avatars/user-1/not-a-photo-key.png", "photos/restored/just-written.jpg", oldConfirmed.StorageKey, recentPending.StorageKey}
	if !slices.Equal(remaining, want) {
		t.Fatalf("remaining objects = %v, want %v", remaining, want)
	}
}

func TestService_Purge_ManyPendingPhotos(t *testing.T) {
	var photos []Photo
	for i := range purgeBatchSize*2 + 5 {
		photos = append(photos, photoAt(fmt.Sprintf("p-%03d", i), purgeNow.Add(-48*time.Hour+time.Duration(i)*time.Second), false))
	}

	report, err := NewService(newFakeRepository(photos...), &fakeStorage{}).Purge(context.Background(), purgeNow)

	if err != nil || report.Pending != len(photos) {
		t.Fatalf("Purge() = %+v, %v, want every pending photo deleted across batches", report, err)
	}
}

func TestService_Purge_KeepsTheRowWhenTheFileCannotBeDeleted(t *testing.T) {
	boom := errors.New("storage down")
	stale := photoAt("stale", purgeNow.Add(-48*time.Hour), false)
	repo := newFakeRepository(stale)

	_, err := NewService(repo, &fakeStorage{deleteErr: boom}).Purge(context.Background(), purgeNow)

	if !errors.Is(err, boom) {
		t.Fatalf("Purge() error = %v, want the storage error", err)
	}
	if _, kept := repo.photos["stale"]; !kept {
		t.Fatal("the row must be kept so that the next run retries the file")
	}
}

func TestService_Purge_StopsOnRepositoryError(t *testing.T) {
	boom := errors.New("database down")
	storage := &fakeStorage{objects: map[string]Object{"photos/u/x.jpg": {}}}

	_, err := NewService(&fakeRepository{photos: map[string]Photo{}, err: boom}, storage).Purge(context.Background(), purgeNow)

	if !errors.Is(err, boom) {
		t.Fatalf("Purge() error = %v, want the repository error", err)
	}
	if len(storage.deleted) != 0 {
		t.Fatal("no object may be deleted when the photos cannot be checked")
	}
}
