package photo

import (
	"context"
	"errors"
	"io"
	"testing"
)

// fakeIdentifier records the files it was sent and returns answer or err.
type fakeIdentifier struct {
	received []string
	answer   Identification
	err      error
}

func (f *fakeIdentifier) Identify(_ context.Context, photo io.Reader, _ string) (Identification, error) {
	data, _ := io.ReadAll(photo)
	f.received = append(f.received, string(data))
	return f.answer, f.err
}

func storageWith(p Photo) *fakeStorage {
	return &fakeStorage{objects: map[string]Object{p.StorageKey: {SizeBytes: 10, ContentType: "image/jpeg"}}}
}

func serviceWith(p Photo, identifier Identifier) *Service {
	svc := NewService(newFakeRepository(p), storageWith(p))
	if identifier != nil {
		svc.SetIdentifier(identifier)
	}
	return svc
}

func TestService_ConfirmAndIdentify_IdentifiesTheStoredFile(t *testing.T) {
	p := pendingPhoto()
	species := "Bellis perennis"
	identifier := &fakeIdentifier{answer: Identification{Species: &species, Confidence: 0.9}}

	got, err := serviceWith(p, identifier).ConfirmAndIdentify(context.Background(), "user-1", p.ID)

	if err != nil || got.IdentifyErr != nil {
		t.Fatalf("ConfirmAndIdentify() error = %v, IdentifyErr = %v", err, got.IdentifyErr)
	}
	if !got.Photo.Confirmed() {
		t.Error("photo not confirmed")
	}
	if got.Identification == nil || *got.Identification.Species != species {
		t.Errorf("Identification = %+v, want species %q", got.Identification, species)
	}
	if len(identifier.received) != 1 || identifier.received[0] != "bytes of "+p.StorageKey {
		t.Errorf("identifier received %q, want the stored file once", identifier.received)
	}
}

func TestService_ConfirmAndIdentify_AgainDoesNotCallTheIdentifier(t *testing.T) {
	p := pendingPhoto()
	identifier := &fakeIdentifier{}
	svc := serviceWith(p, identifier)

	if _, err := svc.ConfirmAndIdentify(context.Background(), "user-1", p.ID); err != nil {
		t.Fatalf("first ConfirmAndIdentify() error = %v", err)
	}
	got, err := svc.ConfirmAndIdentify(context.Background(), "user-1", p.ID)

	if err != nil || !got.Photo.Confirmed() || got.Identification != nil {
		t.Fatalf("second ConfirmAndIdentify() = %+v, %v, want the confirmed photo without identification", got, err)
	}
	if len(identifier.received) != 1 {
		t.Errorf("identifier called %d times, want 1", len(identifier.received))
	}
}

func TestService_ConfirmAndIdentify_WithoutIdentifier(t *testing.T) {
	p := pendingPhoto()

	got, err := serviceWith(p, nil).ConfirmAndIdentify(context.Background(), "user-1", p.ID)

	if err != nil || !got.Photo.Confirmed() || got.Identification != nil || got.IdentifyErr != nil {
		t.Errorf("ConfirmAndIdentify() = %+v, %v, want the confirmed photo only", got, err)
	}
}

func TestService_ConfirmAndIdentify_IdentifierFailure_StillConfirms(t *testing.T) {
	p := pendingPhoto()
	boom := errors.New("ia down")

	got, err := serviceWith(p, &fakeIdentifier{err: boom}).ConfirmAndIdentify(context.Background(), "user-1", p.ID)

	if err != nil || !got.Photo.Confirmed() || got.Identification != nil || !errors.Is(got.IdentifyErr, boom) {
		t.Errorf("ConfirmAndIdentify() = %+v, %v, want the confirmed photo and IdentifyErr %v", got, err, boom)
	}
}

func TestService_ConfirmAndIdentify_ConfirmError_SkipsTheIdentifier(t *testing.T) {
	p := pendingPhoto()
	identifier := &fakeIdentifier{}
	svc := NewService(newFakeRepository(p), &fakeStorage{})
	svc.SetIdentifier(identifier)

	_, err := svc.ConfirmAndIdentify(context.Background(), "user-1", p.ID)

	if !errors.Is(err, ErrNotUploaded) || len(identifier.received) != 0 {
		t.Errorf("ConfirmAndIdentify() error = %v, identifier calls = %d, want %v and none", err, len(identifier.received), ErrNotUploaded)
	}
}

func TestService_Identify_FileMissing(t *testing.T) {
	svc := NewService(newFakeRepository(), &fakeStorage{})
	svc.SetIdentifier(&fakeIdentifier{})

	if _, err := svc.identify(context.Background(), pendingPhoto()); !errors.Is(err, ErrObjectNotFound) {
		t.Errorf("identify() error = %v, want %v", err, ErrObjectNotFound)
	}
}
