package http

import (
	"context"
	nethttp "net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/traily-org/server/internal/domain/photo"
)

const testPhotoID = "0b6c3a52-6f0e-4d5b-9a51-2f6f2f7d8c11"

type fakePhotoService struct {
	requestFn func(ctx context.Context, userID, id string, size int64, takenAt *time.Time) (photo.Upload, error)
	confirmFn func(ctx context.Context, userID, id string) (photo.Confirmation, error)
}

func (f *fakePhotoService) RequestUpload(ctx context.Context, userID, id string, size int64, takenAt *time.Time) (photo.Upload, error) {
	return f.requestFn(ctx, userID, id, size, takenAt)
}

func (f *fakePhotoService) Confirm(ctx context.Context, userID, id string) (photo.Confirmation, error) {
	return f.confirmFn(ctx, userID, id)
}

func servePhotos(t *testing.T, svc *fakePhotoService, r request) (*httptest.ResponseRecorder, envelope) {
	t.Helper()

	srv, err := NewServer(Deps{
		Users:        NewUserHandler(&fakeUserService{}),
		Auth:         noopAuthRoutes{},
		Photos:       NewPhotoHandler(svc),
		Authenticate: testAuthenticate,
	})
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}
	return serveWith(t, srv, r)
}

func TestPhotoHandler_RequestUpload_ValidBody_Returns200WithURL(t *testing.T) {
	expires := time.Date(2026, 11, 20, 10, 15, 0, 0, paris)
	svc := &fakePhotoService{requestFn: func(_ context.Context, userID, id string, size int64, takenAt *time.Time) (photo.Upload, error) {
		if userID != "u-1" || id != testPhotoID || size != 2048 || takenAt == nil {
			t.Errorf("RequestUpload(%q, %q, %d, %v)", userID, id, size, takenAt)
		}
		return photo.Upload{Photo: photo.Photo{ID: id}, URL: "https://s3.test/put", ExpiresAt: expires}, nil
	}}

	rec, env := servePhotos(t, svc, request{
		method: nethttp.MethodPost,
		path:   "/api/v1/photos/upload-url",
		body:   `{"id":"` + testPhotoID + `","size_bytes":2048,"taken_at":"2026-11-20T09:00:00Z"}`,
		userID: "u-1",
	})

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	got := decodeData(t, env)
	if got["photo_id"] != testPhotoID || got["upload_url"] != "https://s3.test/put" || got["expires_at"] != "2026-11-20T08:15:00Z" {
		t.Errorf("data = %v", got)
	}
}

func TestPhotoHandler_RequestUpload_InvalidBody_Returns400(t *testing.T) {
	svc := &fakePhotoService{requestFn: func(context.Context, string, string, int64, *time.Time) (photo.Upload, error) {
		t.Error("service must not be called")
		return photo.Upload{}, nil
	}}

	for name, body := range map[string]string{
		"id not a uuid": `{"id":"photo-1","size_bytes":10}`,
		"missing size":  `{"id":"` + testPhotoID + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			rec, env := servePhotos(t, svc, request{method: nethttp.MethodPost, path: "/api/v1/photos/upload-url", body: body, userID: "u-1"})
			assertError(t, rec, env, nethttp.StatusBadRequest, "VALIDATION_ERROR", "")
		})
	}
}

func TestPhotoHandler_Confirm_NotUploaded_Returns409(t *testing.T) {
	svc := &fakePhotoService{confirmFn: func(context.Context, string, string) (photo.Confirmation, error) {
		return photo.Confirmation{}, photo.ErrNotUploaded
	}}

	rec, env := servePhotos(t, svc, request{method: nethttp.MethodPatch, path: "/api/v1/photos/" + testPhotoID + "/confirm", userID: "u-1"})

	assertError(t, rec, env, nethttp.StatusConflict, "CONFLICT", "photo file not uploaded yet")
}

func TestPhotoHandler_Confirm_Uploaded_Returns200WithSpecies(t *testing.T) {
	confirmed := time.Date(2026, 11, 20, 11, 0, 0, 0, paris)
	species, common := "Bellis perennis", "Pâquerette"
	svc := &fakePhotoService{confirmFn: func(_ context.Context, userID, id string) (photo.Confirmation, error) {
		if userID != "u-1" || id != testPhotoID {
			t.Errorf("Confirm(%q, %q)", userID, id)
		}
		return photo.Confirmation{
			Photo: photo.Photo{ID: id, ConfirmedAt: &confirmed, CreatedAt: confirmed},
			Identification: &photo.Identification{
				Species: &species, CommonName: &common, Confidence: 0.91,
				Alternatives: []photo.Alternative{{Species: species, CommonName: &common, Score: 0.91}},
			},
		}, nil
	}}

	rec, env := servePhotos(t, svc, request{method: nethttp.MethodPatch, path: "/api/v1/photos/" + testPhotoID + "/confirm", userID: "u-1"})

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	got := decodeData(t, env)
	identification, _ := got["identification"].(map[string]any)
	if got["confirmed_at"] != "2026-11-20T09:00:00Z" || identification["common_name"] != "Pâquerette" || identification["confidence"] != 0.91 {
		t.Errorf("data = %v", got)
	}
}

func TestPhotoHandler_Confirm_AIUnavailable_ReturnsNullIdentification(t *testing.T) {
	svc := &fakePhotoService{confirmFn: func(_ context.Context, _, id string) (photo.Confirmation, error) {
		return photo.Confirmation{Photo: photo.Photo{ID: id}}, nil
	}}

	rec, env := servePhotos(t, svc, request{method: nethttp.MethodPatch, path: "/api/v1/photos/" + testPhotoID + "/confirm", userID: "u-1"})

	got := decodeData(t, env)
	if v, ok := got["identification"]; rec.Code != nethttp.StatusOK || !ok || v != nil {
		t.Errorf("status = %d, data = %v; want 200 with identification: null", rec.Code, got)
	}
}

func TestPhotoHandler_Unauthenticated_Returns401(t *testing.T) {
	rec, env := servePhotos(t, &fakePhotoService{}, request{method: nethttp.MethodPatch, path: "/api/v1/photos/" + testPhotoID + "/confirm"})

	assertError(t, rec, env, nethttp.StatusUnauthorized, "UNAUTHORIZED", "")
}
