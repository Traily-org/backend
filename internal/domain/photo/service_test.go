package photo

import (
	"context"
	"errors"
	"io"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// fakeRepository keeps photos in memory.
type fakeRepository struct {
	photos       map[string]Photo
	confirmCalls int
	err          error
}

func newFakeRepository(photos ...Photo) *fakeRepository {
	r := &fakeRepository{photos: map[string]Photo{}}
	for _, p := range photos {
		r.photos[p.ID] = p
	}
	return r
}

func (f *fakeRepository) Create(_ context.Context, p Photo) (Photo, error) {
	if f.err != nil {
		return Photo{}, f.err
	}
	p.CreatedAt = time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	f.photos[p.ID] = p
	return p, nil
}

func (f *fakeRepository) GetByID(_ context.Context, id string) (Photo, error) {
	p, ok := f.photos[id]
	if !ok {
		return Photo{}, ErrNotFound
	}
	return p, nil
}

func (f *fakeRepository) ListPendingBefore(_ context.Context, before time.Time, limit int) ([]Photo, error) {
	if f.err != nil {
		return nil, f.err
	}
	var pending []Photo
	for _, p := range f.photos {
		if !p.Confirmed() && p.CreatedAt.Before(before) {
			pending = append(pending, p)
		}
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].CreatedAt.Before(pending[j].CreatedAt) })
	if len(pending) > limit {
		pending = pending[:limit]
	}
	return pending, nil
}

func (f *fakeRepository) Delete(_ context.Context, id string) error {
	if f.err != nil {
		return f.err
	}
	delete(f.photos, id)
	return nil
}

func (f *fakeRepository) ExistingKeys(_ context.Context, keys []string) (map[string]bool, error) {
	if f.err != nil {
		return nil, f.err
	}
	existing := map[string]bool{}
	for _, p := range f.photos {
		for _, k := range keys {
			if p.StorageKey == k {
				existing[k] = true
			}
		}
	}
	return existing, nil
}

func (f *fakeRepository) Confirm(_ context.Context, id string) (Photo, bool, error) {
	f.confirmCalls++
	p := f.photos[id]
	if p.Confirmed() {
		return p, false, nil
	}
	now := time.Date(2026, 11, 30, 10, 5, 0, 0, time.UTC)
	p.ConfirmedAt = &now
	f.photos[id] = p
	return p, true, nil
}

// fakeStorage records the presigned uploads and serves the stored objects.
type fakeStorage struct {
	presigned   []string
	contentType ContentType
	sizeBytes   int64
	ttl         time.Duration
	objects     map[string]Object
	presignErr  error
	statErr     error
	deleted     []string
	deleteErr   error
	modified    map[string]time.Time
}

func (f *fakeStorage) PresignUpload(_ context.Context, key string, c ContentType, size int64, ttl time.Duration) (Upload, error) {
	if f.presignErr != nil {
		return Upload{}, f.presignErr
	}
	f.presigned = append(f.presigned, key)
	f.contentType, f.sizeBytes, f.ttl = c, size, ttl
	return Upload{Method: "PUT", URL: "https://storage.test/" + key}, nil
}

func (f *fakeStorage) Delete(_ context.Context, key string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, key)
	delete(f.objects, key)
	return nil
}

// WalkObjects serves the objects in pages of two, to exercise paging. An
// object without an entry in modified was last modified long ago.
func (f *fakeStorage) WalkObjects(_ context.Context, prefix string, fn func([]StoredObject) error) error {
	var objects []StoredObject
	for k := range f.objects {
		if strings.HasPrefix(k, prefix) {
			modified, ok := f.modified[k]
			if !ok {
				modified = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
			}
			objects = append(objects, StoredObject{Key: k, LastModified: modified})
		}
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Key < objects[j].Key })
	for len(objects) > 0 {
		n := min(2, len(objects))
		if err := fn(objects[:n]); err != nil {
			return err
		}
		objects = objects[n:]
	}
	return nil
}

func (f *fakeStorage) Stat(_ context.Context, key string) (Object, error) {
	if f.statErr != nil {
		return Object{}, f.statErr
	}
	obj, ok := f.objects[key]
	if !ok {
		return Object{}, ErrObjectNotFound
	}
	return obj, nil
}

func (f *fakeStorage) Open(_ context.Context, key string) (io.ReadCloser, error) {
	if _, ok := f.objects[key]; !ok {
		return nil, ErrObjectNotFound
	}
	return io.NopCloser(strings.NewReader("bytes of " + key)), nil
}

var keyPattern = regexp.MustCompile(`^photos/user-1/[0-9a-f-]{36}\.jpg$`)

func TestService_RequestUpload(t *testing.T) {
	repo, storage := newFakeRepository(), &fakeStorage{}

	p, upload, err := NewService(repo, storage).RequestUpload(context.Background(), UploadRequest{
		UserID: "user-1", ContentType: ContentTypeJPEG, SizeBytes: 2048,
	})
	if err != nil {
		t.Fatalf("RequestUpload() error = %v", err)
	}

	if p.UserID != "user-1" || p.Confirmed() {
		t.Fatalf("photo = %+v, want a pending photo of user-1", p)
	}
	if !keyPattern.MatchString(p.StorageKey) || p.StorageKey != StorageKey("user-1", p.ID, ContentTypeJPEG) {
		t.Fatalf("storage key = %q, want photos/<user>/<photo id>.jpg", p.StorageKey)
	}
	if _, stored := repo.photos[p.ID]; !stored {
		t.Fatal("the photo must be stored before the upload")
	}
	if len(storage.presigned) != 1 || storage.presigned[0] != p.StorageKey {
		t.Fatalf("presigned keys = %v, want the photo key", storage.presigned)
	}
	if storage.contentType != ContentTypeJPEG || storage.sizeBytes != 2048 || storage.ttl != UploadTTL {
		t.Fatalf("presigned %s, %d bytes, ttl %v", storage.contentType, storage.sizeBytes, storage.ttl)
	}
	if upload.URL == "" {
		t.Fatal("upload URL is empty")
	}
}

func TestService_RequestUpload_Validation(t *testing.T) {
	tests := []struct {
		name string
		req  UploadRequest
		want error
	}{
		{"unsupported type", UploadRequest{UserID: "u", ContentType: "image/gif", SizeBytes: 1}, ErrUnsupportedContentType},
		{"not an image", UploadRequest{UserID: "u", ContentType: "text/html", SizeBytes: 1}, ErrUnsupportedContentType},
		{"empty file", UploadRequest{UserID: "u", ContentType: ContentTypePNG, SizeBytes: 0}, ErrInvalidSize},
		{"negative size", UploadRequest{UserID: "u", ContentType: ContentTypePNG, SizeBytes: -1}, ErrInvalidSize},
		{"too large", UploadRequest{UserID: "u", ContentType: ContentTypePNG, SizeBytes: MaxSizeBytes + 1}, ErrInvalidSize},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, storage := newFakeRepository(), &fakeStorage{}

			_, _, err := NewService(repo, storage).RequestUpload(context.Background(), tt.req)

			if !errors.Is(err, tt.want) {
				t.Fatalf("RequestUpload() error = %v, want %v", err, tt.want)
			}
			if len(repo.photos) != 0 || len(storage.presigned) != 0 {
				t.Fatal("an invalid request must neither store a photo nor presign an upload")
			}
		})
	}
}

func TestService_RequestUpload_AcceptsMaxSize(t *testing.T) {
	_, _, err := NewService(newFakeRepository(), &fakeStorage{}).RequestUpload(context.Background(), UploadRequest{
		UserID: "u", ContentType: ContentTypeHEIC, SizeBytes: MaxSizeBytes,
	})
	if err != nil {
		t.Fatalf("RequestUpload() error = %v, want the maximum size accepted", err)
	}
}

func TestService_RequestUpload_StorageError(t *testing.T) {
	boom := errors.New("boom")

	_, _, err := NewService(newFakeRepository(), &fakeStorage{presignErr: boom}).RequestUpload(context.Background(), UploadRequest{
		UserID: "u", ContentType: ContentTypeJPEG, SizeBytes: 1,
	})

	if !errors.Is(err, boom) {
		t.Fatalf("RequestUpload() error = %v, want the storage error", err)
	}
}

func pendingPhoto() Photo {
	return Photo{ID: "photo-1", UserID: "user-1", StorageKey: "photos/user-1/photo-1.jpg"}
}

func TestService_Confirm(t *testing.T) {
	repo := newFakeRepository(pendingPhoto())
	storage := &fakeStorage{objects: map[string]Object{
		"photos/user-1/photo-1.jpg": {SizeBytes: 2048, ContentType: "image/jpeg"},
	}}

	p, err := NewService(repo, storage).Confirm(context.Background(), "user-1", "photo-1")
	if err != nil {
		t.Fatalf("Confirm() error = %v", err)
	}
	if !p.Confirmed() {
		t.Fatal("the photo must be confirmed")
	}
}

func TestService_Confirm_AlreadyConfirmed(t *testing.T) {
	confirmed := pendingPhoto()
	at := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	confirmed.ConfirmedAt = &at
	repo := newFakeRepository(confirmed)

	p, err := NewService(repo, &fakeStorage{statErr: errors.New("must not be called")}).Confirm(context.Background(), "user-1", "photo-1")
	if err != nil {
		t.Fatalf("Confirm() error = %v", err)
	}
	if p.ConfirmedAt == nil || !p.ConfirmedAt.Equal(at) || repo.confirmCalls != 0 {
		t.Fatalf("Confirm() = %+v, want the photo unchanged", p)
	}
}

func TestService_Confirm_Errors(t *testing.T) {
	boom := errors.New("boom")

	tests := []struct {
		name    string
		userID  string
		photoID string
		objects map[string]Object
		statErr error
		want    error
	}{
		{"unknown photo", "user-1", "missing", nil, nil, ErrNotFound},
		{"photo of someone else", "user-2", "photo-1", nil, nil, ErrNotFound},
		{"file not uploaded", "user-1", "photo-1", nil, nil, ErrNotUploaded},
		{"file not an image", "user-1", "photo-1", map[string]Object{"photos/user-1/photo-1.jpg": {SizeBytes: 10, ContentType: "text/html"}}, nil, ErrUploadMismatch},
		{"file too large", "user-1", "photo-1", map[string]Object{"photos/user-1/photo-1.jpg": {SizeBytes: MaxSizeBytes + 1, ContentType: "image/jpeg"}}, nil, ErrUploadMismatch},
		{"empty file", "user-1", "photo-1", map[string]Object{"photos/user-1/photo-1.jpg": {SizeBytes: 0, ContentType: "image/jpeg"}}, nil, ErrUploadMismatch},
		{"storage failure", "user-1", "photo-1", nil, boom, boom},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository(pendingPhoto())
			storage := &fakeStorage{objects: tt.objects, statErr: tt.statErr}

			_, err := NewService(repo, storage).Confirm(context.Background(), tt.userID, tt.photoID)

			if !errors.Is(err, tt.want) {
				t.Fatalf("Confirm() error = %v, want %v", err, tt.want)
			}
			if repo.confirmCalls != 0 {
				t.Fatal("the photo must not be confirmed")
			}
		})
	}
}
