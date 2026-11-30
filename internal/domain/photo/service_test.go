package photo

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

const (
	alice   = "user-alice"
	bob     = "user-bob"
	photoID = "0b6c3a52-6f0e-4d5b-9a51-2f6f2f7d8c11"
)

var fixedNow = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

// memRepo is an in-memory Repository.
type memRepo struct{ photos map[string]Photo }

func (r *memRepo) Create(_ context.Context, p Photo) (Photo, error) {
	p.CreatedAt = fixedNow
	r.photos[p.ID] = p
	return p, nil
}

func (r *memRepo) GetByID(_ context.Context, id string) (Photo, error) {
	p, ok := r.photos[id]
	if !ok {
		return Photo{}, ErrNotFound
	}
	return p, nil
}

func (r *memRepo) MarkConfirmed(_ context.Context, id string, at time.Time) (Photo, error) {
	p := r.photos[id]
	p.ConfirmedAt = &at
	r.photos[id] = p
	return p, nil
}

// fakeStorage records presigned keys and stores the keys listed in objects.
type fakeStorage struct {
	objects   map[string]bool
	presigned []string
	err       error
}

func (s *fakeStorage) PresignUpload(_ context.Context, key string, _ int64, _ time.Duration) (string, error) {
	s.presigned = append(s.presigned, key)
	return "https://s3.test/" + key + "?signed", s.err
}

func (s *fakeStorage) Exists(_ context.Context, key string) (bool, error) {
	return s.objects[key], s.err
}

func (s *fakeStorage) Open(_ context.Context, key string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("bytes of " + key)), s.err
}

// fakeIdentifier records the photos it receives.
type fakeIdentifier struct {
	received []string
	err      error
}

func (f *fakeIdentifier) Identify(_ context.Context, photo io.Reader, _ string) (Identification, error) {
	data, _ := io.ReadAll(photo)
	f.received = append(f.received, string(data))
	species := "Bellis perennis"
	return Identification{Species: &species, Confidence: 0.9}, f.err
}

func newTestService() (*Service, *memRepo, *fakeStorage) {
	repo := &memRepo{photos: map[string]Photo{}}
	storage := &fakeStorage{objects: map[string]bool{}}
	svc := NewService(repo, storage, nil)
	svc.now = func() time.Time { return fixedNow }
	return svc, repo, storage
}

func TestRequestUpload_NewPhoto_CreatesItAndReturnsURL(t *testing.T) {
	svc, repo, _ := newTestService()

	up, err := svc.RequestUpload(context.Background(), alice, photoID, 1024, nil)
	if err != nil {
		t.Fatalf("RequestUpload() error = %v", err)
	}

	wantKey := "photos/" + alice + "/" + photoID
	if up.Photo.StorageKey != wantKey || repo.photos[photoID].UserID != alice {
		t.Errorf("stored photo = %+v, want key %q owned by alice", repo.photos[photoID], wantKey)
	}
	if up.URL != "https://s3.test/"+wantKey+"?signed" {
		t.Errorf("URL = %q", up.URL)
	}
	if !up.ExpiresAt.Equal(fixedNow.Add(UploadURLTTL)) {
		t.Errorf("ExpiresAt = %v, want now + %v", up.ExpiresAt, UploadURLTTL)
	}
}

func TestRequestUpload_Retry_ReturnsFreshURLWithoutDuplicate(t *testing.T) {
	svc, repo, storage := newTestService()
	ctx := context.Background()

	for range 2 {
		if _, err := svc.RequestUpload(ctx, alice, photoID, 1024, nil); err != nil {
			t.Fatalf("RequestUpload() error = %v", err)
		}
	}

	if len(repo.photos) != 1 || len(storage.presigned) != 2 {
		t.Errorf("photos = %d, presigned = %d; want 1 photo and 2 URLs", len(repo.photos), len(storage.presigned))
	}
}

func TestRequestUpload_Rejections(t *testing.T) {
	confirmed := fixedNow
	tests := []struct {
		name   string
		stored *Photo
		user   string
		size   int64
		want   error
	}{
		{name: "empty file", user: alice, size: 0, want: ErrInvalidSize},
		{name: "too large", user: alice, size: MaxSizeBytes + 1, want: ErrInvalidSize},
		{name: "other user's photo", stored: &Photo{ID: photoID, UserID: bob}, user: alice, size: 1, want: ErrNotFound},
		{name: "already uploaded", stored: &Photo{ID: photoID, UserID: alice, ConfirmedAt: &confirmed}, user: alice, size: 1, want: ErrAlreadyConfirmed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo, storage := newTestService()
			if tt.stored != nil {
				repo.photos[photoID] = *tt.stored
			}

			_, err := svc.RequestUpload(context.Background(), tt.user, photoID, tt.size, nil)

			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if len(storage.presigned) != 0 {
				t.Error("no URL must be signed on rejection")
			}
		})
	}
}

func TestConfirm_FileStored_SetsConfirmedAt(t *testing.T) {
	svc, repo, storage := newTestService()
	ctx := context.Background()
	up, _ := svc.RequestUpload(ctx, alice, photoID, 1024, nil)
	storage.objects[up.Photo.StorageKey] = true

	got, err := svc.Confirm(ctx, alice, photoID)
	if err != nil {
		t.Fatalf("Confirm() error = %v", err)
	}

	p := got.Photo
	if got.Identification != nil {
		t.Error("no identifier: identification must be nil")
	}
	if p.ConfirmedAt == nil || !p.ConfirmedAt.Equal(fixedNow) || repo.photos[photoID].ConfirmedAt == nil {
		t.Errorf("Confirm() = %+v, want ConfirmedAt = now, persisted", p)
	}
}

func TestConfirm_FileMissing_ReturnsErrNotUploaded(t *testing.T) {
	svc, repo, _ := newTestService()
	ctx := context.Background()
	_, _ = svc.RequestUpload(ctx, alice, photoID, 1024, nil)

	_, err := svc.Confirm(ctx, alice, photoID)

	if !errors.Is(err, ErrNotUploaded) {
		t.Errorf("error = %v, want ErrNotUploaded", err)
	}
	if repo.photos[photoID].ConfirmedAt != nil {
		t.Error("photo must stay unconfirmed")
	}
}

func TestConfirm_AlreadyConfirmed_KeepsDateAndIdentifiesAgain(t *testing.T) {
	svc, repo, _ := newTestService()
	identifier := &fakeIdentifier{}
	svc.identifier = identifier
	earlier := fixedNow.Add(-time.Hour)
	repo.photos[photoID] = Photo{ID: photoID, UserID: alice, StorageKey: "k", ConfirmedAt: &earlier}

	got, err := svc.Confirm(context.Background(), alice, photoID)

	if err != nil || !got.Photo.ConfirmedAt.Equal(earlier) {
		t.Errorf("Confirm() = %+v, %v; want unchanged confirmation date", got, err)
	}
	if got.Identification == nil || len(identifier.received) != 1 {
		t.Error("a retried confirm must still return the identification")
	}
}

func TestConfirm_WithIdentifier_SendsStoredFileAndReturnsSpecies(t *testing.T) {
	svc, _, storage := newTestService()
	identifier := &fakeIdentifier{}
	svc.identifier = identifier
	ctx := context.Background()
	up, _ := svc.RequestUpload(ctx, alice, photoID, 1024, nil)
	storage.objects[up.Photo.StorageKey] = true

	got, err := svc.Confirm(ctx, alice, photoID)

	if err != nil {
		t.Fatalf("Confirm() error = %v", err)
	}
	if want := "bytes of " + up.Photo.StorageKey; len(identifier.received) != 1 || identifier.received[0] != want {
		t.Errorf("identifier received %q, want %q", identifier.received, want)
	}
	if got.Identification == nil || *got.Identification.Species != "Bellis perennis" {
		t.Errorf("Identification = %+v, want Bellis perennis", got.Identification)
	}
}

func TestConfirm_IdentifierDown_StillConfirms(t *testing.T) {
	svc, repo, storage := newTestService()
	svc.identifier = &fakeIdentifier{err: errors.New("connection refused")}
	ctx := context.Background()
	up, _ := svc.RequestUpload(ctx, alice, photoID, 1024, nil)
	storage.objects[up.Photo.StorageKey] = true

	got, err := svc.Confirm(ctx, alice, photoID)

	if err != nil || got.Identification != nil || repo.photos[photoID].ConfirmedAt == nil {
		t.Errorf("Confirm() = %+v, %v; want confirmed photo without identification", got, err)
	}
}

func TestConfirm_OtherUsersPhoto_ReturnsErrNotFound(t *testing.T) {
	svc, repo, _ := newTestService()
	repo.photos[photoID] = Photo{ID: photoID, UserID: bob}

	_, err := svc.Confirm(context.Background(), alice, photoID)

	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}
