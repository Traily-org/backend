package http

import (
	"context"
	"encoding/json"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/species"
)

const testPhotoID = "11111111-1111-4111-8111-111111111111"

type fakeObservationService struct {
	createFn func(ctx context.Context, in observation.CreateInput) (observation.Observation, error)
	getFn    func(ctx context.Context, viewerID, id string) (observation.Observation, error)
	listFn   func(ctx context.Context, userID string, f observation.Filter) (observation.Page, error)
	updateFn func(ctx context.Context, userID, id string, changes observation.Changes) (observation.Observation, error)
	deleteFn func(ctx context.Context, userID, id string) error
}

func (f *fakeObservationService) Create(ctx context.Context, in observation.CreateInput) (observation.Observation, error) {
	return f.createFn(ctx, in)
}

func (f *fakeObservationService) Get(ctx context.Context, viewerID, id string) (observation.Observation, error) {
	return f.getFn(ctx, viewerID, id)
}

func (f *fakeObservationService) ListMine(ctx context.Context, userID string, flt observation.Filter) (observation.Page, error) {
	return f.listFn(ctx, userID, flt)
}

func (f *fakeObservationService) Update(ctx context.Context, userID, id string, changes observation.Changes) (observation.Observation, error) {
	return f.updateFn(ctx, userID, id, changes)
}

func (f *fakeObservationService) Delete(ctx context.Context, userID, id string) error {
	return f.deleteFn(ctx, userID, id)
}

func serveObservations(t *testing.T, svc *fakeObservationService, method, path, body, userID string) (*httptest.ResponseRecorder, envelope) {
	t.Helper()

	srv, err := NewServer(Deps{
		Users:        NewUserHandler(&fakeUserService{}),
		Auth:         noopAuthRoutes{},
		Observations: NewObservationHandler(svc),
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

func sampleObservation() observation.Observation {
	photo, confidence := testPhotoID, 0.91
	return observation.Observation{
		ID:     "o-1",
		UserID: "u-1",
		Species: &observation.SpeciesSummary{
			ID: "s-1", ScientificName: "Bellis perennis", CommonName: "Pâquerette", Category: species.CategoryFlora,
		},
		PhotoID:          &photo,
		Location:         observation.Coordinate{Longitude: 6.13, Latitude: 45.9},
		Confidence:       &confidence,
		ValidationStatus: observation.StatusPending,
		Visibility:       observation.VisibilityPublic,
		ObservedAt:       createdAt,
		CreatedAt:        createdAt,
		UpdatedAt:        createdAt,
	}
}

func TestObservationHandler_Create_Returns201(t *testing.T) {
	svc := &fakeObservationService{createFn: func(_ context.Context, in observation.CreateInput) (observation.Observation, error) {
		if in.UserID != "u-1" || in.PhotoID != testPhotoID || in.Location != (observation.Coordinate{Longitude: 0, Latitude: 45.9}) {
			t.Errorf("Create() input = %+v", in)
		}
		if in.Species == nil || in.Species.ScientificName != "Bellis perennis" || in.Species.ID != "" {
			t.Errorf("species = %+v", in.Species)
		}
		if in.Confidence == nil || *in.Confidence != 0.91 || in.Visibility != observation.VisibilityPrivate {
			t.Errorf("confidence = %v, visibility = %q", in.Confidence, in.Visibility)
		}
		if in.ObservedAt == nil || !in.ObservedAt.Equal(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)) {
			t.Errorf("observed_at = %v", in.ObservedAt)
		}
		return sampleObservation(), nil
	}}

	rec, env := serveObservations(t, svc, nethttp.MethodPost, "/api/v1/observations", `{
		"photo_id": "`+testPhotoID+`",
		"scientific_name": "Bellis perennis",
		"location": {"longitude": 0, "latitude": 45.9},
		"confidence": 0.91,
		"observed_at": "2026-11-30T10:00:00+01:00",
		"visibility": "private"
	}`, "u-1")

	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("status = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	data := decodeData(t, env)
	sp, _ := data["species"].(map[string]any)
	loc, _ := data["location"].(map[string]any)
	if data["id"] != "o-1" || sp["common_name"] != "Pâquerette" || sp["category"] != "flora" || loc["latitude"] != 45.9 {
		t.Fatalf("data = %v", data)
	}
	if data["observed_at"] != "2026-10-29T10:00:00Z" || data["validation_status"] != "pending" {
		t.Fatalf("observed_at = %v, validation_status = %v", data["observed_at"], data["validation_status"])
	}
}

func TestObservationHandler_Create_InvalidPayload_Returns400(t *testing.T) {
	location := `"location": {"longitude": 6, "latitude": 45}`
	for name, body := range map[string]string{
		"missing photo":           `{` + location + `}`,
		"photo not a uuid":        `{"photo_id": "x", ` + location + `}`,
		"missing location":        `{"photo_id": "` + testPhotoID + `"}`,
		"missing latitude":        `{"photo_id": "` + testPhotoID + `", "location": {"longitude": 6}}`,
		"species id not a uuid":   `{"photo_id": "` + testPhotoID + `", "species_id": "bellis", ` + location + `}`,
		"unknown visibility":      `{"photo_id": "` + testPhotoID + `", "visibility": "everyone", ` + location + `}`,
		"scientific name too big": `{"photo_id": "` + testPhotoID + `", "scientific_name": "` + strings.Repeat("a", 201) + `", ` + location + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			svc := &fakeObservationService{createFn: func(context.Context, observation.CreateInput) (observation.Observation, error) {
				t.Fatal("the service must not be called")
				return observation.Observation{}, nil
			}}

			rec, env := serveObservations(t, svc, nethttp.MethodPost, "/api/v1/observations", body, "u-1")

			if rec.Code != nethttp.StatusBadRequest || env.Error == nil || env.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("status = %d, error = %+v, want 400 VALIDATION_ERROR", rec.Code, env.Error)
			}
		})
	}
}

func TestObservationHandler_Create_DomainErrors(t *testing.T) {
	tests := []struct {
		err        error
		wantStatus int
	}{
		{observation.ErrPhotoNotFound, nethttp.StatusNotFound},
		{observation.ErrPhotoNotConfirmed, nethttp.StatusConflict},
		{observation.ErrPhotoAlreadyObserved, nethttp.StatusConflict},
		{observation.ErrSpeciesNotFound, nethttp.StatusBadRequest},
	}
	for _, tt := range tests {
		svc := &fakeObservationService{createFn: func(context.Context, observation.CreateInput) (observation.Observation, error) {
			return observation.Observation{}, tt.err
		}}

		rec, _ := serveObservations(t, svc, nethttp.MethodPost, "/api/v1/observations",
			`{"photo_id": "`+testPhotoID+`", "location": {"longitude": 6, "latitude": 45}}`, "u-1")

		if rec.Code != tt.wantStatus {
			t.Errorf("%v: status = %d, want %d", tt.err, rec.Code, tt.wantStatus)
		}
	}
}

func TestObservationHandler_Get(t *testing.T) {
	svc := &fakeObservationService{getFn: func(_ context.Context, viewerID, id string) (observation.Observation, error) {
		if viewerID != "u-2" || id != "o-1" {
			t.Errorf("Get(%q, %q)", viewerID, id)
		}
		return observation.Observation{}, observation.ErrNotFound
	}}

	rec, env := serveObservations(t, svc, nethttp.MethodGet, "/api/v1/observations/o-1", "", "u-2")

	if rec.Code != nethttp.StatusNotFound || env.Error == nil || env.Error.Code != "NOT_FOUND" {
		t.Fatalf("status = %d, error = %+v, want 404", rec.Code, env.Error)
	}
}

func TestObservationHandler_ListMine(t *testing.T) {
	svc := &fakeObservationService{listFn: func(_ context.Context, userID string, f observation.Filter) (observation.Page, error) {
		if userID != "u-1" || f.Category == nil || *f.Category != species.CategoryFauna || f.Limit != 10 || f.Offset != 5 {
			t.Errorf("ListMine(%q, %+v)", userID, f)
		}
		return observation.Page{Items: []observation.Observation{sampleObservation()}, Total: 6, Limit: 10, Offset: 5}, nil
	}}

	rec, env := serveObservations(t, svc, nethttp.MethodGet, "/api/v1/users/me/observations?category=fauna&limit=10&offset=5", "", "u-1")

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var page struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(env.Data, &page); err != nil || page.Total != 6 || len(page.Items) != 1 {
		t.Fatalf("data = %s (err %v)", env.Data, err)
	}

	for _, path := range []string{"/api/v1/users/me/observations?category=fungi", "/api/v1/users/me/observations?limit=0"} {
		rec, _ := serveObservations(t, &fakeObservationService{}, nethttp.MethodGet, path, "", "u-1")
		if rec.Code != nethttp.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", path, rec.Code)
		}
	}
}

func TestObservationHandler_Update(t *testing.T) {
	svc := &fakeObservationService{updateFn: func(_ context.Context, userID, id string, changes observation.Changes) (observation.Observation, error) {
		if userID != "u-1" || id != "o-1" {
			t.Errorf("Update(%q, %q)", userID, id)
		}
		if changes.Species == nil || changes.Species.ID != "22222222-2222-4222-8222-222222222222" {
			t.Errorf("species = %+v", changes.Species)
		}
		if changes.Visibility == nil || *changes.Visibility != observation.VisibilityFriends {
			t.Errorf("visibility = %v", changes.Visibility)
		}
		return sampleObservation(), nil
	}}

	rec, _ := serveObservations(t, svc, nethttp.MethodPatch, "/api/v1/observations/o-1",
		`{"species_id": "22222222-2222-4222-8222-222222222222", "visibility": "friends"}`, "u-1")

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
}

func TestObservationHandler_Update_EmptyBodyChangesNothing(t *testing.T) {
	svc := &fakeObservationService{updateFn: func(_ context.Context, _, _ string, changes observation.Changes) (observation.Observation, error) {
		if changes.Species != nil || changes.Visibility != nil {
			t.Errorf("changes = %+v, want none", changes)
		}
		return sampleObservation(), nil
	}}

	rec, _ := serveObservations(t, svc, nethttp.MethodPatch, "/api/v1/observations/o-1", `{}`, "u-1")

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestObservationHandler_Delete(t *testing.T) {
	var deleted string
	svc := &fakeObservationService{deleteFn: func(_ context.Context, userID, id string) error {
		deleted = userID + "/" + id
		return nil
	}}

	rec, _ := serveObservations(t, svc, nethttp.MethodDelete, "/api/v1/observations/o-1", "", "u-1")

	if rec.Code != nethttp.StatusNoContent || deleted != "u-1/o-1" {
		t.Fatalf("status = %d, deleted = %q", rec.Code, deleted)
	}
}

func TestObservationRoutes_RequireAuthentication(t *testing.T) {
	for _, tt := range []struct{ method, path string }{
		{nethttp.MethodPost, "/api/v1/observations"},
		{nethttp.MethodGet, "/api/v1/observations/o-1"},
		{nethttp.MethodPatch, "/api/v1/observations/o-1"},
		{nethttp.MethodDelete, "/api/v1/observations/o-1"},
		{nethttp.MethodGet, "/api/v1/users/me/observations"},
	} {
		rec, _ := serveObservations(t, &fakeObservationService{}, tt.method, tt.path, `{}`, "")
		if rec.Code != nethttp.StatusUnauthorized {
			t.Errorf("%s %s: status = %d, want 401", tt.method, tt.path, rec.Code)
		}
	}
}
