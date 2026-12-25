//go:build integration

package http_test

import (
	"bytes"
	"encoding/json"
	nethttp "net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/traily-org/server/internal/adapters/http"
	"github.com/traily-org/server/internal/adapters/http/middleware"
	"github.com/traily-org/server/internal/auth"
	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/photo"
	"github.com/traily-org/server/internal/domain/trailsession"
	"github.com/traily-org/server/internal/domain/user"
	"github.com/traily-org/server/internal/infrastructure/objectstore"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/testutil"
)

// newPhotoFlow wires the real repositories, services, middlewares and router
// on the shared test database and the test Garage, as cmd/main.go does, with
// the photo and observation routes. It reuses the request helpers of the
// report flow.
func newPhotoFlow(t *testing.T) *reportFlow {
	t.Helper()
	gin.SetMode(gin.TestMode)

	pool := testutil.NewPool(t)
	g := testutil.NewGarage(t)
	users := user.NewService(postgres.NewUserRepository(pool))
	authService := auth.NewService(users, postgres.NewRefreshTokenRepository(pool), auth.Config{
		AccessSecret:  []byte(strings.Repeat("a", 32)),
		RefreshSecret: []byte(strings.Repeat("r", 32)),
		AccessTTL:     15 * time.Minute,
		RefreshTTL:    30 * 24 * time.Hour,
		Issuer:        "traily-test",
	})
	store := objectstore.New(objectstore.Config{
		Endpoint:       g.Endpoint,
		PublicEndpoint: g.Endpoint,
		Region:         g.Region,
		Bucket:         g.Bucket,
		AccessKey:      g.AccessKey,
		SecretKey:      g.SecretKey,
	})

	srv, err := http.NewServer(http.Deps{
		Users:         http.NewUserHandler(users),
		Auth:          http.NewAuthHandler(authService),
		Photos:        http.NewPhotoHandler(photo.NewService(postgres.NewPhotoRepository(pool), store)),
		Observations:  http.NewObservationHandler(observation.NewService(postgres.NewObservationRepository(pool))),
		TrailSessions: http.NewTrailSessionHandler(trailsession.NewService(postgres.NewTrailSessionRepository(pool))),
		Authenticate:  middleware.Authenticate(authService),
	})
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}
	return &reportFlow{t: t, h: srv.Handler(), pool: pool}
}

type photoUpload struct {
	Photo struct {
		ID          string  `json:"id"`
		UserID      string  `json:"user_id"`
		StorageKey  string  `json:"storage_key"`
		ConfirmedAt *string `json:"confirmed_at"`
	} `json:"photo"`
	Upload struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
	} `json:"upload"`
}

// requestUpload asks the API for the upload of a file of size bytes.
func (f *reportFlow) requestUpload(token string, size int) photoUpload {
	f.t.Helper()

	status, env := f.call(nethttp.MethodPost, "/api/v1/photos", token,
		`{"content_type":"image/jpeg","size_bytes":`+jsonInt(size)+`}`)
	expectStatus(f.t, "request upload", status, nethttp.StatusCreated)

	var up photoUpload
	if err := json.Unmarshal(env.Data, &up); err != nil {
		f.t.Fatalf("decode upload: %v", err)
	}
	return up
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// uploadToStorage sends body straight to the storage, as the mobile app does,
// following the instructions returned by the API.
func uploadToStorage(t *testing.T, up photoUpload, body []byte) {
	t.Helper()

	req, err := nethttp.NewRequest(up.Upload.Method, up.Upload.URL, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("build upload request: %v", err)
	}
	for name, value := range up.Upload.Headers {
		req.Header.Set(name, value)
	}
	resp, err := nethttp.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	resp.Body.Close()
	expectStatus(t, "upload to storage", resp.StatusCode, nethttp.StatusOK)
}

func TestPhotoFlow_UploadThroughPresignedURLThenConfirm(t *testing.T) {
	f := newPhotoFlow(t)
	aliceID, alice := f.signUp("alice", user.RoleUser)
	_, bob := f.signUp("bob", user.RoleUser)
	body := bytes.Repeat([]byte{0xFF, 0xD8}, 512)

	up := f.requestUpload(alice, len(body))
	if up.Photo.UserID != aliceID || up.Photo.ConfirmedAt != nil {
		t.Fatalf("photo = %+v, want a pending photo of alice", up.Photo)
	}
	if !strings.HasPrefix(up.Photo.StorageKey, "photos/"+aliceID+"/") {
		t.Fatalf("storage key = %q, want it under alice's prefix", up.Photo.StorageKey)
	}
	confirm := "/api/v1/photos/" + up.Photo.ID + "/confirm"

	status, env := f.call(nethttp.MethodPost, confirm, alice, "")
	expectStatus(t, "confirm before upload", status, nethttp.StatusConflict)
	if env.Error == nil || env.Error.Code != "CONFLICT" {
		t.Fatalf("confirm before upload: error = %+v, want CONFLICT", env.Error)
	}

	uploadToStorage(t, up, body)

	status, _ = f.call(nethttp.MethodPost, confirm, bob, "")
	expectStatus(t, "confirm someone else's photo", status, nethttp.StatusNotFound)

	status, env = f.call(nethttp.MethodPost, confirm, alice, "")
	expectStatus(t, "confirm", status, nethttp.StatusOK)
	var confirmed struct {
		ConfirmedAt *string `json:"confirmed_at"`
	}
	if err := json.Unmarshal(env.Data, &confirmed); err != nil || confirmed.ConfirmedAt == nil {
		t.Fatalf("confirmed photo = %s (err %v), want confirmed_at set", env.Data, err)
	}

	status, env = f.call(nethttp.MethodPost, confirm, alice, "")
	expectStatus(t, "confirm again", status, nethttp.StatusOK)
	var again struct {
		ConfirmedAt *string `json:"confirmed_at"`
	}
	if err := json.Unmarshal(env.Data, &again); err != nil || again.ConfirmedAt == nil || *again.ConfirmedAt != *confirmed.ConfirmedAt {
		t.Fatalf("confirming again = %s (err %v), want the first confirmation date", env.Data, err)
	}
}

func TestPhotoFlow_RejectsInvalidUploads(t *testing.T) {
	f := newPhotoFlow(t)
	_, alice := f.signUp("alice", user.RoleUser)

	for name, body := range map[string]string{
		"unsupported type": `{"content_type":"image/gif","size_bytes":10}`,
		"too large":        `{"content_type":"image/jpeg","size_bytes":` + jsonInt(photo.MaxSizeBytes+1) + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			status, env := f.call(nethttp.MethodPost, "/api/v1/photos", alice, body)
			expectStatus(t, name, status, nethttp.StatusBadRequest)
			if env.Error == nil || env.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("error = %+v, want VALIDATION_ERROR", env.Error)
			}
		})
	}

	var count int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM photos`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("stored photos = %d (err %v), want none", count, err)
	}
}
