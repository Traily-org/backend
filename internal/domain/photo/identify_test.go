package photo

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

// fakeIdentifier records the file it was sent and returns answer or err.
type fakeIdentifier struct {
	received string
	answer   Identification
	err      error
}

func (f *fakeIdentifier) Identify(_ context.Context, photo io.Reader, _ string) (Identification, error) {
	data, _ := io.ReadAll(photo)
	f.received = string(data)
	return f.answer, f.err
}

func confirmedPhoto() Photo {
	at := time.Now()
	return Photo{ID: "photo-1", UserID: "user-1", StorageKey: "photos/user-1/photo-1.jpg", ConfirmedAt: &at}
}

func storageWith(p Photo) *fakeStorage {
	return &fakeStorage{objects: map[string]Object{p.StorageKey: {SizeBytes: 10, ContentType: "image/jpeg"}}}
}

func TestService_Identify_SendsStoredFileToIdentifier(t *testing.T) {
	p := confirmedPhoto()
	species := "Bellis perennis"
	identifier := &fakeIdentifier{answer: Identification{Species: &species, Confidence: 0.9}}
	svc := NewService(newFakeRepository(), storageWith(p))
	svc.SetIdentifier(identifier)

	got, err := svc.Identify(context.Background(), p)

	if err != nil {
		t.Fatalf("Identify() error = %v", err)
	}
	if got == nil || *got.Species != species {
		t.Errorf("Identify() = %+v, want species %q", got, species)
	}
	if identifier.received != "bytes of "+p.StorageKey {
		t.Errorf("identifier received %q, want the stored file", identifier.received)
	}
}

func TestService_Identify_WithoutIdentifier_ReturnsNil(t *testing.T) {
	p := confirmedPhoto()

	got, err := NewService(newFakeRepository(), storageWith(p)).Identify(context.Background(), p)

	if got != nil || err != nil {
		t.Errorf("Identify() = %v, %v, want nil, nil", got, err)
	}
}

func TestService_Identify_Errors(t *testing.T) {
	boom := errors.New("ia down")
	pending := confirmedPhoto()
	pending.ConfirmedAt = nil

	tests := []struct {
		name    string
		photo   Photo
		storage *fakeStorage
		err     error
		wantErr error
	}{
		{"unconfirmed photo", pending, storageWith(pending), nil, ErrNotUploaded},
		{"file missing", confirmedPhoto(), &fakeStorage{}, nil, ErrObjectNotFound},
		{"identifier fails", confirmedPhoto(), storageWith(confirmedPhoto()), boom, boom},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(newFakeRepository(), tt.storage)
			svc.SetIdentifier(&fakeIdentifier{err: tt.err})

			got, err := svc.Identify(context.Background(), tt.photo)

			if got != nil || !errors.Is(err, tt.wantErr) {
				t.Errorf("Identify() = %v, %v, want nil, %v", got, err, tt.wantErr)
			}
		})
	}
}
