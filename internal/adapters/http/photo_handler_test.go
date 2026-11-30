package http

import (
	"context"
	"encoding/json"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/traily-org/server/internal/domain/photo"
)

type fakePhotoService struct {
	requestFn  func(ctx context.Context, req photo.UploadRequest) (photo.Photo, photo.Upload, error)
	confirmFn  func(ctx context.Context, userID, id string) (photo.Photo, error)
	identifyFn func(ctx context.Context, p photo.Photo) (*photo.Identification, error)
}

func (f *fakePhotoService) RequestUpload(ctx context.Context, req photo.UploadRequest) (photo.Photo, photo.Upload, error) {
	return f.requestFn(ctx, req)
}

func (f *fakePhotoService) ConfirmAndIdentify(ctx context.Context, userID, id string) (photo.Confirmation, error) {
	p, err := f.confirmFn(ctx, userID, id)
	if err != nil || f.identifyFn == nil {
		return photo.Confirmation{Photo: p}, err
	}
	identification, err := f.identifyFn(ctx, p)
	return photo.Confirmation{Photo: p, Identification: identification, IdentifyErr: err}, nil
}

func servePhotos(t *testing.T, svc *fakePhotoService, method, path, body, userID string) (*httptest.ResponseRecorder, envelope) {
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
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if userID != "" {
		req.Header.Set(testUserHeader, userID)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	var env envelope
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("invalid JSON body %q: %v", rec.Body.String(), err)
		}
	}
	return rec, env
}

func TestPhotoHandler_RequestUpload_Returns201WithPhotoAndUpload(t *testing.T) {
	expires := time.Date(2026, 11, 30, 11, 15, 0, 0, paris)
	svc := &fakePhotoService{requestFn: func(_ context.Context, req photo.UploadRequest) (photo.Photo, photo.Upload, error) {
		if req.UserID != "u-1" || req.ContentType != photo.ContentTypeJPEG || req.SizeBytes != 2048 {
			t.Errorf("RequestUpload() request = %+v", req)
		}
		return photo.Photo{ID: "p-1", UserID: req.UserID, StorageKey: "photos/u-1/p-1.jpg", CreatedAt: createdAt},
			photo.Upload{
				Method:    "PUT",
				URL:       "http://localhost:3900/traily/photos/u-1/p-1.jpg?X-Amz-Signature=abc",
				Headers:   map[string]string{"Content-Type": "image/jpeg", "Content-Length": "2048"},
				ExpiresAt: expires,
			}, nil
	}}

	rec, env := servePhotos(t, svc, nethttp.MethodPost, "/api/v1/photos", `{"content_type":"image/jpeg","size_bytes":2048}`, "u-1")

	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %s)", rec.Code, rec.Body.String())
	}
	var data struct {
		Photo  map[string]any `json:"photo"`
		Upload struct {
			Method    string            `json:"method"`
			URL       string            `json:"url"`
			Headers   map[string]string `json:"headers"`
			ExpiresAt string            `json:"expires_at"`
		} `json:"upload"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("data: %v", err)
	}
	wantPhoto := map[string]any{
		"id": "p-1", "user_id": "u-1", "storage_key": "photos/u-1/p-1.jpg",
		"confirmed_at": nil, "created_at": "2026-10-29T10:00:00Z",
	}
	for k, v := range wantPhoto {
		if data.Photo[k] != v {
			t.Errorf("photo[%q] = %v, want %v", k, data.Photo[k], v)
		}
	}
	if data.Upload.Method != "PUT" || !strings.Contains(data.Upload.URL, "X-Amz-Signature") {
		t.Errorf("upload = %+v", data.Upload)
	}
	if data.Upload.Headers["Content-Type"] != "image/jpeg" || data.Upload.Headers["Content-Length"] != "2048" {
		t.Errorf("upload headers = %v", data.Upload.Headers)
	}
	if data.Upload.ExpiresAt != "2026-11-30T09:15:00Z" {
		t.Errorf("expires_at = %q, want a UTC date", data.Upload.ExpiresAt)
	}
}

func TestPhotoHandler_RequestUpload_InvalidPayload_Returns400(t *testing.T) {
	for name, body := range map[string]string{
		"missing body":         ``,
		"missing content type": `{"size_bytes":10}`,
		"missing size":         `{"content_type":"image/png"}`,
		"size not a number":    `{"content_type":"image/png","size_bytes":"big"}`,
	} {
		t.Run(name, func(t *testing.T) {
			svc := &fakePhotoService{requestFn: func(context.Context, photo.UploadRequest) (photo.Photo, photo.Upload, error) {
				t.Fatal("the service must not be called")
				return photo.Photo{}, photo.Upload{}, nil
			}}

			rec, env := servePhotos(t, svc, nethttp.MethodPost, "/api/v1/photos", body, "u-1")

			if rec.Code != nethttp.StatusBadRequest || env.Error == nil || env.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("status = %d, error = %+v, want 400 VALIDATION_ERROR", rec.Code, env.Error)
			}
		})
	}
}

func TestPhotoHandler_RequestUpload_DomainValidation_Returns400(t *testing.T) {
	svc := &fakePhotoService{requestFn: func(context.Context, photo.UploadRequest) (photo.Photo, photo.Upload, error) {
		return photo.Photo{}, photo.Upload{}, photo.ErrUnsupportedContentType
	}}

	rec, env := servePhotos(t, svc, nethttp.MethodPost, "/api/v1/photos", `{"content_type":"image/gif","size_bytes":10}`, "u-1")

	if rec.Code != nethttp.StatusBadRequest || env.Error == nil || env.Error.Message != photo.ErrUnsupportedContentType.Message {
		t.Fatalf("status = %d, error = %+v", rec.Code, env.Error)
	}
}

func TestPhotoHandler_Confirm_Returns200WithConfirmedPhoto(t *testing.T) {
	confirmedAt := time.Date(2026, 11, 30, 11, 5, 0, 0, paris)
	svc := &fakePhotoService{confirmFn: func(_ context.Context, userID, id string) (photo.Photo, error) {
		if userID != "u-1" || id != "p-1" {
			t.Errorf("Confirm(%q, %q)", userID, id)
		}
		return photo.Photo{ID: id, UserID: userID, StorageKey: "photos/u-1/p-1.jpg", ConfirmedAt: &confirmedAt, CreatedAt: createdAt}, nil
	}}

	rec, env := servePhotos(t, svc, nethttp.MethodPost, "/api/v1/photos/p-1/confirm", "", "u-1")

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if got := decodeData(t, env)["confirmed_at"]; got != "2026-11-30T09:05:00Z" {
		t.Fatalf("confirmed_at = %v, want a UTC date", got)
	}
}

func TestPhotoHandler_Confirm_ReturnsIdentification(t *testing.T) {
	species, name := "Bellis perennis", "Pâquerette"
	svc := &fakePhotoService{
		confirmFn: func(_ context.Context, userID, id string) (photo.Photo, error) {
			return photo.Photo{ID: id, UserID: userID}, nil
		},
		identifyFn: func(_ context.Context, p photo.Photo) (*photo.Identification, error) {
			if p.ID != "p-1" {
				t.Errorf("Identify(%q), want the confirmed photo", p.ID)
			}
			return &photo.Identification{
				Species: &species, CommonName: &name, Confidence: 0.91,
				Alternatives: []photo.Alternative{{Species: species, CommonName: &name, Score: 0.91}},
			}, nil
		},
	}

	rec, env := servePhotos(t, svc, nethttp.MethodPost, "/api/v1/photos/p-1/confirm", "", "u-1")

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	var data struct {
		ID             string `json:"id"`
		Identification *struct {
			Species      string `json:"species"`
			CommonName   string `json:"common_name"`
			Alternatives []struct {
				Species string `json:"species"`
			} `json:"alternatives"`
		} `json:"identification"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("invalid data: %v", err)
	}
	if data.ID != "p-1" || data.Identification == nil || data.Identification.Species != species ||
		data.Identification.CommonName != name || len(data.Identification.Alternatives) != 1 {
		t.Fatalf("data = %s, want the photo with its identification", env.Data)
	}
}

func TestPhotoHandler_Confirm_IdentificationFailure_StillConfirms(t *testing.T) {
	svc := &fakePhotoService{
		confirmFn: func(_ context.Context, userID, id string) (photo.Photo, error) {
			return photo.Photo{ID: id, UserID: userID}, nil
		},
		identifyFn: func(context.Context, photo.Photo) (*photo.Identification, error) {
			return nil, errDatabase
		},
	}

	rec, env := servePhotos(t, svc, nethttp.MethodPost, "/api/v1/photos/p-1/confirm", "", "u-1")

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if got, ok := decodeData(t, env)["identification"]; !ok || got != nil {
		t.Fatalf("identification = %v, want null", got)
	}
}

func TestPhotoHandler_Confirm_Errors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"not found", photo.ErrNotFound, nethttp.StatusNotFound, "NOT_FOUND"},
		{"not uploaded", photo.ErrNotUploaded, nethttp.StatusConflict, "CONFLICT"},
		{"mismatch", photo.ErrUploadMismatch, nethttp.StatusBadRequest, "VALIDATION_ERROR"},
		{"storage failure", errDatabase, nethttp.StatusInternalServerError, "INTERNAL_ERROR"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &fakePhotoService{confirmFn: func(context.Context, string, string) (photo.Photo, error) {
				return photo.Photo{}, tt.err
			}}

			rec, env := servePhotos(t, svc, nethttp.MethodPost, "/api/v1/photos/p-1/confirm", "", "u-1")

			if rec.Code != tt.wantStatus || env.Error == nil || env.Error.Code != tt.wantCode {
				t.Fatalf("status = %d, error = %+v, want %d %s", rec.Code, env.Error, tt.wantStatus, tt.wantCode)
			}
		})
	}
}

func TestPhotoRoutes_RequireAuthentication(t *testing.T) {
	for _, path := range []string{"/api/v1/photos", "/api/v1/photos/p-1/confirm"} {
		t.Run(path, func(t *testing.T) {
			rec, env := servePhotos(t, &fakePhotoService{}, nethttp.MethodPost, path, `{"content_type":"image/png","size_bytes":1}`, "")

			if rec.Code != nethttp.StatusUnauthorized || env.Error == nil || env.Error.Code != "UNAUTHORIZED" {
				t.Fatalf("status = %d, error = %+v, want 401 UNAUTHORIZED", rec.Code, env.Error)
			}
		})
	}
}
