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
	"github.com/traily-org/server/internal/domain/trail"
	"github.com/traily-org/server/internal/domain/trailsession"
)

const (
	testSessionID    = "7b0c5a52-6a53-4b8e-9b59-0d5c5a0c1f11"
	trailSessionPath = "/api/v1/trail-sessions/" + testSessionID
)

type fakeTrailSessionService struct {
	saveFn   func(r trailsession.Recording) (trailsession.Session, bool, error)
	getFn    func(viewerID, id string) (trailsession.Session, error)
	listFn   func(userID string, limit, offset int) (trailsession.Page, error)
	updateFn func(userID, id string, changes trailsession.Changes) (trailsession.Session, error)
	deleteFn func(userID, id string) error
}

func (f *fakeTrailSessionService) Save(_ context.Context, r trailsession.Recording) (trailsession.Session, bool, error) {
	return f.saveFn(r)
}

func (f *fakeTrailSessionService) Get(_ context.Context, viewerID, id string) (trailsession.Session, error) {
	return f.getFn(viewerID, id)
}

func (f *fakeTrailSessionService) ListMine(_ context.Context, userID string, limit, offset int) (trailsession.Page, error) {
	return f.listFn(userID, limit, offset)
}

func (f *fakeTrailSessionService) Update(_ context.Context, userID, id string, changes trailsession.Changes) (trailsession.Session, error) {
	return f.updateFn(userID, id, changes)
}

func (f *fakeTrailSessionService) Delete(_ context.Context, userID, id string) error {
	return f.deleteFn(userID, id)
}

func serveTrailSessions(t *testing.T, svc *fakeTrailSessionService, method, path, body, userID string) (*httptest.ResponseRecorder, envelope) {
	t.Helper()

	srv, err := NewServer(Deps{
		Users:         NewUserHandler(&fakeUserService{}),
		Auth:          noopAuthRoutes{},
		TrailSessions: NewTrailSessionHandler(svc),
		Authenticate:  testAuthenticate,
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

func sampleTrailSession() trailsession.Session {
	ended, distance, moving := createdAt.Add(3*time.Hour), 8400.5, 9000
	return trailsession.Session{
		ID: testSessionID, UserID: "u-1", StartedAt: createdAt, EndedAt: &ended,
		DistanceMeters: &distance, MovingTimeSeconds: &moving,
		Path:       []trail.Coordinate{{Longitude: 6.1, Latitude: 45.9}, {Longitude: 6.2, Latitude: 45.8}},
		Visibility: observation.VisibilityPrivate, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

func TestTrailSessionHandler_Save_Start_Returns201(t *testing.T) {
	svc := &fakeTrailSessionService{saveFn: func(r trailsession.Recording) (trailsession.Session, bool, error) {
		if r.ID != testSessionID || r.UserID != "u-1" || r.EndedAt != nil || r.Path != nil || r.Visibility != "" {
			t.Errorf("recording = %+v", r)
		}
		if !r.StartedAt.Equal(time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)) {
			t.Errorf("started_at = %v", r.StartedAt)
		}
		return trailsession.Session{ID: r.ID, UserID: r.UserID, StartedAt: r.StartedAt, Visibility: observation.VisibilityPrivate}, true, nil
	}}

	rec, env := serveTrailSessions(t, svc, nethttp.MethodPut, trailSessionPath, `{"started_at": "2026-12-20T09:00:00+01:00"}`, "u-1")

	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("status = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	data := decodeData(t, env)
	if data["status"] != "in_progress" || data["started_at"] != "2026-12-20T08:00:00Z" || data["ended_at"] != nil || data["visibility"] != "private" {
		t.Fatalf("data = %v", data)
	}
}

func TestTrailSessionHandler_Save_End_Returns200WithoutThePath(t *testing.T) {
	svc := &fakeTrailSessionService{saveFn: func(r trailsession.Recording) (trailsession.Session, bool, error) {
		if r.EndedAt == nil || *r.DistanceMeters != 8400.5 || *r.MovingTimeSeconds != 9000 || *r.ElevationGainMeters != 0 || r.ElevationLossMeters != nil {
			t.Errorf("recording = %+v", r)
		}
		if len(r.Path) != 2 || r.Path[1] != (trail.Coordinate{Longitude: 6.2, Latitude: 45.8}) || r.Visibility != observation.VisibilityPublic {
			t.Errorf("path = %v, visibility = %q", r.Path, r.Visibility)
		}
		return sampleTrailSession(), false, nil
	}}

	rec, env := serveTrailSessions(t, svc, nethttp.MethodPut, trailSessionPath, `{
		"started_at": "2026-12-20T09:00:00Z", "ended_at": "2026-12-20T12:00:00Z",
		"distance_meters": 8400.5, "moving_time_seconds": 9000, "elevation_gain_meters": 0,
		"path": {"type": "LineString", "coordinates": [[6.1, 45.9, 900], [6.2, 45.8]]},
		"visibility": "public"
	}`, "u-1")

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	data := decodeData(t, env)
	if _, ok := data["path"]; ok || data["status"] != "finished" {
		t.Fatalf("data = %v, want finished, without the path", data)
	}
}

func TestTrailSessionHandler_Save_InvalidPayload_Returns400(t *testing.T) {
	for name, body := range map[string]string{
		"no start":           `{}`,
		"trail not a uuid":   `{"started_at": "2026-12-20T09:00:00Z", "trail_id": "loop"}`,
		"unknown visibility": `{"started_at": "2026-12-20T09:00:00Z", "visibility": "everyone"}`,
		"path of one point":  `{"started_at": "2026-12-20T09:00:00Z", "path": {"type": "LineString", "coordinates": [[6, 45]]}}`,
		"path not a line":    `{"started_at": "2026-12-20T09:00:00Z", "path": {"type": "Point", "coordinates": [[6, 45], [6, 46]]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			rec, env := serveTrailSessions(t, &fakeTrailSessionService{}, nethttp.MethodPut, trailSessionPath, body, "u-1")
			if rec.Code != nethttp.StatusBadRequest || env.Error == nil || env.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("status = %d, error = %+v, want 400 VALIDATION_ERROR", rec.Code, env.Error)
			}
		})
	}
}

func TestTrailSessionHandler_Save_DomainErrors(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want int
	}{
		{trailsession.ErrIDTaken, nethttp.StatusConflict},
		{trailsession.ErrInvalidID, nethttp.StatusBadRequest},
		{trailsession.ErrMissingResults, nethttp.StatusBadRequest},
	} {
		svc := &fakeTrailSessionService{saveFn: func(trailsession.Recording) (trailsession.Session, bool, error) {
			return trailsession.Session{}, false, tt.err
		}}
		rec, _ := serveTrailSessions(t, svc, nethttp.MethodPut, trailSessionPath, `{"started_at": "2026-12-20T09:00:00Z"}`, "u-1")
		if rec.Code != tt.want {
			t.Errorf("%v: status = %d, want %d", tt.err, rec.Code, tt.want)
		}
	}
}

func TestTrailSessionHandler_Get(t *testing.T) {
	svc := &fakeTrailSessionService{getFn: func(viewerID, id string) (trailsession.Session, error) {
		if viewerID != "u-1" || id != testSessionID {
			return trailsession.Session{}, trailsession.ErrNotFound
		}
		return sampleTrailSession(), nil
	}}

	rec, env := serveTrailSessions(t, svc, nethttp.MethodGet, trailSessionPath, "", "u-1")
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	data := decodeData(t, env)
	path, _ := data["path"].(map[string]any)
	if data["id"] != testSessionID || path["type"] != "LineString" {
		t.Fatalf("data = %v, want the path", data)
	}

	if rec, _ = serveTrailSessions(t, svc, nethttp.MethodGet, trailSessionPath, "", "u-2"); rec.Code != nethttp.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestTrailSessionHandler_ListMine(t *testing.T) {
	svc := &fakeTrailSessionService{listFn: func(userID string, limit, offset int) (trailsession.Page, error) {
		if userID != "u-1" || limit != 5 || offset != 10 {
			t.Errorf("ListMine(%q, %d, %d)", userID, limit, offset)
		}
		return trailsession.Page{Items: []trailsession.Session{sampleTrailSession()}, Total: 11, Limit: 5, Offset: 10}, nil
	}}

	rec, env := serveTrailSessions(t, svc, nethttp.MethodGet, "/api/v1/users/me/trail-sessions?limit=5&offset=10", "", "u-1")
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	data := decodeData(t, env)
	items, _ := data["items"].([]any)
	if len(items) != 1 || data["total"] != 11.0 || data["limit"] != 5.0 || data["offset"] != 10.0 {
		t.Fatalf("data = %v", data)
	}

	for _, query := range []string{"limit=0", "limit=101", "offset=-1"} {
		if rec, _ := serveTrailSessions(t, svc, nethttp.MethodGet, "/api/v1/users/me/trail-sessions?"+query, "", "u-1"); rec.Code != nethttp.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", query, rec.Code)
		}
	}
}

func TestTrailSessionHandler_UpdateAndDelete(t *testing.T) {
	svc := &fakeTrailSessionService{
		updateFn: func(userID, id string, changes trailsession.Changes) (trailsession.Session, error) {
			if userID != "u-1" || id != testSessionID || *changes.Note != "" || *changes.Visibility != observation.VisibilityPublic {
				t.Errorf("Update(%q, %q, %+v)", userID, id, changes)
			}
			return sampleTrailSession(), nil
		},
		deleteFn: func(userID, _ string) error {
			if userID != "u-1" {
				return trailsession.ErrNotFound
			}
			return nil
		},
	}

	if rec, _ := serveTrailSessions(t, svc, nethttp.MethodPatch, trailSessionPath, `{"note": "", "visibility": "public"}`, "u-1"); rec.Code != nethttp.StatusOK {
		t.Fatalf("PATCH status = %d, want 200", rec.Code)
	}
	if rec, _ := serveTrailSessions(t, svc, nethttp.MethodPatch, trailSessionPath, `{"visibility": "everyone"}`, "u-1"); rec.Code != nethttp.StatusBadRequest {
		t.Fatalf("invalid PATCH status = %d, want 400", rec.Code)
	}
	if rec, _ := serveTrailSessions(t, svc, nethttp.MethodDelete, trailSessionPath, "", "u-1"); rec.Code != nethttp.StatusNoContent {
		t.Fatalf("DELETE status = %d, want 204", rec.Code)
	}
	if rec, _ := serveTrailSessions(t, svc, nethttp.MethodDelete, trailSessionPath, "", "u-2"); rec.Code != nethttp.StatusNotFound {
		t.Fatalf("DELETE by someone else status = %d, want 404", rec.Code)
	}
}

func TestTrailSessionHandler_RequiresAuthentication(t *testing.T) {
	for _, r := range [][2]string{
		{nethttp.MethodPut, trailSessionPath}, {nethttp.MethodGet, trailSessionPath},
		{nethttp.MethodPatch, trailSessionPath}, {nethttp.MethodDelete, trailSessionPath},
		{nethttp.MethodGet, "/api/v1/users/me/trail-sessions"},
	} {
		if rec, _ := serveTrailSessions(t, &fakeTrailSessionService{}, r[0], r[1], "", ""); rec.Code != nethttp.StatusUnauthorized {
			t.Errorf("%s %s: status = %d, want 401", r[0], r[1], rec.Code)
		}
	}
	if _, err := NewServer(Deps{TrailSessions: NewTrailSessionHandler(&fakeTrailSessionService{})}); err == nil {
		t.Error("NewServer() accepted trail session routes without Authenticate")
	}
}
