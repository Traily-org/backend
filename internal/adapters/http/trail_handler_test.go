package http

import (
	"context"
	"encoding/json"
	"errors"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/traily-org/server/internal/domain/trail"
)

type fakeTrailService struct {
	getFn    func(ctx context.Context, viewerID, id string) (trail.Trail, error)
	listFn   func(ctx context.Context, viewerID, userID string) ([]trail.Trail, error)
	createFn func(ctx context.Context, t trail.Trail) (trail.Trail, error)
	wpFn     func(ctx context.Context, viewerID, id string) ([]trail.Waypoint, error)
	addWpFn  func(ctx context.Context, userID, id string, in trail.WaypointInput) (trail.Waypoint, error)
}

func (f *fakeTrailService) Waypoints(ctx context.Context, viewerID, id string) ([]trail.Waypoint, error) {
	return f.wpFn(ctx, viewerID, id)
}

func (f *fakeTrailService) AddWaypoint(ctx context.Context, userID, id string, in trail.WaypointInput) (trail.Waypoint, error) {
	return f.addWpFn(ctx, userID, id, in)
}

func (f *fakeTrailService) Get(ctx context.Context, viewerID, id string) (trail.Trail, error) {
	return f.getFn(ctx, viewerID, id)
}

func (f *fakeTrailService) ListByUser(ctx context.Context, viewerID, userID string) ([]trail.Trail, error) {
	return f.listFn(ctx, viewerID, userID)
}

func (f *fakeTrailService) Create(ctx context.Context, t trail.Trail) (trail.Trail, error) {
	return f.createFn(ctx, t)
}

const (
	sampleUserID = "6f1c2c1e-3a53-4a52-9d6c-1d4d4f6a7b10"
	otherUserID  = "9b2d7e4a-5c61-4f0e-8a3b-2e7f1c9d0a42"
)

var (
	ownerID     = sampleUserID
	description = "Boucle autour du lac"
	duration    = 5400
	sampleTrail = trail.Trail{
		ID:                       "trail-1",
		UserID:                   &ownerID,
		Name:                     "Tour du lac",
		Description:              &description,
		Difficulty:               trail.DifficultyEasy,
		DistanceMeters:           4200.5,
		ElevationGainMeters:      120,
		ElevationLossMeters:      118,
		EstimatedDurationSeconds: &duration,
		Path: []trail.Coordinate{
			{Longitude: 6.1294, Latitude: 45.8992},
			{Longitude: 6.1301, Latitude: 45.9004},
		},
		IsPublished: true,
		CreatedAt:   createdAt,
		UpdatedAt:   createdAt,
	}
)

const createTrailBody = `{
	"name": "Tour du lac",
	"description": "Boucle autour du lac",
	"difficulty": "easy",
	"distance_meters": 4200.5,
	"elevation_gain_meters": 120,
	"elevation_loss_meters": 118,
	"estimated_duration_seconds": 5400,
	"path": {"type": "LineString", "coordinates": [[6.1294, 45.8992], [6.1301, 45.9004]]}
}`

// serveTrail sends a request authenticated as sampleUserID.
func serveTrail(t *testing.T, svc *fakeTrailService, method, path, body string) (*httptest.ResponseRecorder, envelope) {
	t.Helper()
	return serveTrailAs(t, svc, method, path, body, sampleUserID)
}

// serveTrailAs sends a request authenticated as userID, or anonymous when
// userID is empty.
func serveTrailAs(t *testing.T, svc *fakeTrailService, method, path, body, userID string) (*httptest.ResponseRecorder, envelope) {
	t.Helper()

	srv, err := NewServer(Deps{
		Users:        NewUserHandler(&fakeUserService{}),
		Auth:         noopAuthRoutes{},
		Trails:       NewTrailHandler(svc),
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
			t.Fatalf("response body is not valid JSON: %v (%s)", err, rec.Body.String())
		}
	}

	return rec, env
}

func echoCreate(received *trail.Trail) func(context.Context, trail.Trail) (trail.Trail, error) {
	return func(_ context.Context, tr trail.Trail) (trail.Trail, error) {
		*received = tr
		tr.ID = "trail-1"
		tr.CreatedAt = createdAt
		tr.UpdatedAt = createdAt
		return tr, nil
	}
}

func TestCreateTrail_Created(t *testing.T) {
	var received trail.Trail
	rec, env := serveTrail(t, &fakeTrailService{createFn: echoCreate(&received)}, nethttp.MethodPost, "/api/v1/trails", createTrailBody)

	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, nethttp.StatusCreated, rec.Body.String())
	}

	if received.UserID == nil || *received.UserID != sampleUserID {
		t.Fatalf("service received user = %v, want %q", received.UserID, sampleUserID)
	}
	if received.Name != "Tour du lac" || received.Difficulty != trail.DifficultyEasy {
		t.Fatalf("service received %+v", received)
	}
	if received.DistanceMeters != 4200.5 || received.ElevationGainMeters != 120 || received.ElevationLossMeters != 118 {
		t.Fatalf("service received metrics %+v", received)
	}
	wantPath := []trail.Coordinate{{Longitude: 6.1294, Latitude: 45.8992}, {Longitude: 6.1301, Latitude: 45.9004}}
	if len(received.Path) != 2 || received.Path[0] != wantPath[0] || received.Path[1] != wantPath[1] {
		t.Fatalf("service received path %v, want %v", received.Path, wantPath)
	}
	if !received.IsPublished {
		t.Fatal("a trail is published by default")
	}
	if received.IsOfficial {
		t.Fatal("a client cannot create an official trail")
	}

	var data map[string]any
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("data is not an object: %v", err)
	}
	if data["id"] != "trail-1" || data["user_id"] != sampleUserID || data["name"] != "Tour du lac" {
		t.Fatalf("unexpected data: %v", data)
	}
	path, _ := data["path"].(map[string]any)
	if path["type"] != "LineString" {
		t.Fatalf("path = %v, want a GeoJSON LineString", data["path"])
	}
	if data["created_at"] != "2026-10-29T10:00:00Z" {
		t.Fatalf("created_at = %v, want a UTC date", data["created_at"])
	}
	if _, leaked := data["password"]; leaked {
		t.Fatal("unexpected field in response")
	}
}

func TestCreateTrail_OwnerIsTheAuthenticatedUser(t *testing.T) {
	var received trail.Trail
	body := strings.Replace(createTrailBody, `{`, `{"user_id": "`+otherUserID+`",`, 1)

	rec, _ := serveTrail(t, &fakeTrailService{createFn: echoCreate(&received)}, nethttp.MethodPost, "/api/v1/trails", body)

	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, nethttp.StatusCreated, rec.Body.String())
	}
	if received.UserID == nil || *received.UserID != sampleUserID {
		t.Fatalf("service received user = %v, want the authenticated %q", received.UserID, sampleUserID)
	}
}

func TestTrailRoutes_RequireAuthentication(t *testing.T) {
	for _, tt := range []struct{ method, path, body string }{
		{nethttp.MethodPost, "/api/v1/trails", createTrailBody},
		{nethttp.MethodGet, "/api/v1/trails/trail-1", ""},
		{nethttp.MethodGet, "/api/v1/trails?user_id=" + sampleUserID, ""},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			rec, env := serveTrailAs(t, &fakeTrailService{}, tt.method, tt.path, tt.body, "")

			if rec.Code != nethttp.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", rec.Code, nethttp.StatusUnauthorized)
			}
			if env.Error == nil || env.Error.Code != "UNAUTHORIZED" {
				t.Fatalf("error = %+v, want UNAUTHORIZED", env.Error)
			}
		})
	}
}

func TestCreateTrail_IgnoresOfficialFlag(t *testing.T) {
	var received trail.Trail
	body := strings.Replace(createTrailBody, `"difficulty": "easy",`, `"difficulty": "easy", "is_official": true,`, 1)

	rec, _ := serveTrail(t, &fakeTrailService{createFn: echoCreate(&received)}, nethttp.MethodPost, "/api/v1/trails", body)

	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("status = %d, want %d", rec.Code, nethttp.StatusCreated)
	}
	if received.IsOfficial {
		t.Fatal("is_official must not be settable through the API")
	}
}

func TestCreateTrail_UnpublishedAndZeroMetrics(t *testing.T) {
	var received trail.Trail
	body := `{
		"name": "Plat",
		"distance_meters": 1000,
		"elevation_gain_meters": 0,
		"elevation_loss_meters": 0,
		"is_published": false,
		"path": {"type": "LineString", "coordinates": [[1, 2, 350], [3, 4, 360]]}
	}`

	rec, _ := serveTrail(t, &fakeTrailService{createFn: echoCreate(&received)}, nethttp.MethodPost, "/api/v1/trails", body)

	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, nethttp.StatusCreated, rec.Body.String())
	}
	if received.IsPublished {
		t.Fatal("is_published=false must be honoured")
	}
	if received.Difficulty != "" {
		t.Fatalf("difficulty = %q, want it left to the domain default", received.Difficulty)
	}
	if received.Path[0] != (trail.Coordinate{Longitude: 1, Latitude: 2}) {
		t.Fatalf("path[0] = %v, want altitude dropped", received.Path[0])
	}
}

func TestCreateTrail_ValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{"empty body", ``, "request body is required"},
		{"invalid JSON", `{`, "request body is not valid JSON"},
		{"missing name", strings.Replace(createTrailBody, `"name": "Tour du lac",`, ``, 1), "name: is required"},
		{"unknown difficulty", strings.Replace(createTrailBody, `"easy"`, `"impossible"`, 1), "difficulty: must be one of"},
		{"missing distance", strings.Replace(createTrailBody, `"distance_meters": 4200.5,`, ``, 1), "distance_meters: is required"},
		{"negative distance", strings.Replace(createTrailBody, `4200.5`, `-1`, 1), "distance_meters: must be greater than or equal to 0"},
		{"negative elevation gain", strings.Replace(createTrailBody, `"elevation_gain_meters": 120`, `"elevation_gain_meters": -5`, 1), "elevation_gain_meters: must be greater than or equal to 0"},
		{"negative duration", strings.Replace(createTrailBody, `5400`, `-1`, 1), "estimated_duration_seconds: must be greater than or equal to 0"},
		{"missing path", `{"name": "x", "distance_meters": 1, "elevation_gain_meters": 0, "elevation_loss_meters": 0}`, "path: is required"},
		{"path not a LineString", strings.Replace(createTrailBody, `"LineString"`, `"Point"`, 1), "type: is invalid"},
		{"path with one point", strings.Replace(createTrailBody, `[[6.1294, 45.8992], [6.1301, 45.9004]]`, `[[6.1294, 45.8992]]`, 1), "coordinates: must be at least 2"},
		{"point with one value", strings.Replace(createTrailBody, `[6.1301, 45.9004]`, `[6.1301]`, 1), "must be at least 2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			svc := &fakeTrailService{createFn: func(context.Context, trail.Trail) (trail.Trail, error) {
				called = true
				return trail.Trail{}, nil
			}}

			rec, env := serveTrail(t, svc, nethttp.MethodPost, "/api/v1/trails", tt.body)

			if rec.Code != nethttp.StatusBadRequest {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, nethttp.StatusBadRequest, rec.Body.String())
			}
			if env.Error == nil || env.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("error = %+v, want VALIDATION_ERROR", env.Error)
			}
			if !strings.Contains(env.Error.Message, tt.want) {
				t.Fatalf("message = %q, want it to contain %q", env.Error.Message, tt.want)
			}
			if called {
				t.Fatal("the service must not be called on an invalid payload")
			}
		})
	}
}

func TestCreateTrail_ServiceErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantMsg    string
	}{
		{"domain validation", trail.ErrInvalidCoordinate, nethttp.StatusBadRequest, "VALIDATION_ERROR", trail.ErrInvalidCoordinate.Message},
		{"unexpected failure", errDatabase, nethttp.StatusInternalServerError, "INTERNAL_ERROR", "internal server error"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &fakeTrailService{createFn: func(context.Context, trail.Trail) (trail.Trail, error) {
				return trail.Trail{}, tt.err
			}}

			rec, env := serveTrail(t, svc, nethttp.MethodPost, "/api/v1/trails", createTrailBody)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if env.Error == nil || env.Error.Code != tt.wantCode || env.Error.Message != tt.wantMsg {
				t.Fatalf("error = %+v, want %s %q", env.Error, tt.wantCode, tt.wantMsg)
			}
			if strings.Contains(rec.Body.String(), "SQLSTATE") {
				t.Fatalf("database detail leaked: %s", rec.Body.String())
			}
		})
	}
}

func TestGetTrail(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		var gotViewer, gotID string
		svc := &fakeTrailService{getFn: func(_ context.Context, viewerID, id string) (trail.Trail, error) {
			gotViewer, gotID = viewerID, id
			return sampleTrail, nil
		}}

		rec, env := serveTrail(t, svc, nethttp.MethodGet, "/api/v1/trails/trail-1", "")

		if rec.Code != nethttp.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, nethttp.StatusOK)
		}
		if gotViewer != sampleUserID || gotID != "trail-1" {
			t.Fatalf("service received viewer %q and id %q", gotViewer, gotID)
		}
		var data trailResponse
		if err := json.Unmarshal(env.Data, &data); err != nil {
			t.Fatalf("data is not a trail: %v", err)
		}
		if data.ID != "trail-1" || data.Difficulty != "easy" || len(data.Path.Coordinates) != 2 || data.Path.Coordinates[1][1] != 45.9004 {
			t.Fatalf("unexpected trail: %+v", data)
		}
		if data.CreatedAt.Location() != time.UTC {
			t.Fatalf("created_at location = %v, want UTC", data.CreatedAt.Location())
		}
	})

	t.Run("not found", func(t *testing.T) {
		svc := &fakeTrailService{getFn: func(context.Context, string, string) (trail.Trail, error) {
			return trail.Trail{}, trail.ErrNotFound
		}}

		rec, env := serveTrail(t, svc, nethttp.MethodGet, "/api/v1/trails/missing", "")

		if rec.Code != nethttp.StatusNotFound {
			t.Fatalf("status = %d, want %d", rec.Code, nethttp.StatusNotFound)
		}
		if env.Error == nil || env.Error.Code != "NOT_FOUND" {
			t.Fatalf("error = %+v, want NOT_FOUND", env.Error)
		}
	})
}

func TestListTrails(t *testing.T) {
	t.Run("returns the trails of the user", func(t *testing.T) {
		var gotViewer, gotUserID string
		svc := &fakeTrailService{listFn: func(_ context.Context, viewerID, userID string) ([]trail.Trail, error) {
			gotViewer, gotUserID = viewerID, userID
			return []trail.Trail{sampleTrail, sampleTrail}, nil
		}}

		rec, env := serveTrailAs(t, svc, nethttp.MethodGet, "/api/v1/trails?user_id="+sampleUserID, "", otherUserID)

		if rec.Code != nethttp.StatusOK {
			t.Fatalf("status = %d, want %d (%s)", rec.Code, nethttp.StatusOK, rec.Body.String())
		}
		if gotViewer != otherUserID || gotUserID != sampleUserID {
			t.Fatalf("service received viewer %q and user %q, want %q and %q", gotViewer, gotUserID, otherUserID, sampleUserID)
		}
		var data []trailResponse
		if err := json.Unmarshal(env.Data, &data); err != nil || len(data) != 2 {
			t.Fatalf("data = %s, want 2 trails (err %v)", env.Data, err)
		}
	})

	t.Run("no trail is an empty array", func(t *testing.T) {
		svc := &fakeTrailService{listFn: func(context.Context, string, string) ([]trail.Trail, error) {
			return nil, nil
		}}

		rec, env := serveTrail(t, svc, nethttp.MethodGet, "/api/v1/trails?user_id="+sampleUserID, "")

		if rec.Code != nethttp.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, nethttp.StatusOK)
		}
		if string(env.Data) != "[]" {
			t.Fatalf("data = %s, want []", env.Data)
		}
	})

	for name, path := range map[string]string{
		"missing user_id":     "/api/v1/trails",
		"user_id not a UUID":  "/api/v1/trails?user_id=bob",
		"user_id left blank ": "/api/v1/trails?user_id=",
	} {
		t.Run(name, func(t *testing.T) {
			svc := &fakeTrailService{listFn: func(context.Context, string, string) ([]trail.Trail, error) {
				t.Fatal("the service must not be called")
				return nil, errors.New("unreachable")
			}}

			rec, env := serveTrail(t, svc, nethttp.MethodGet, path, "")

			if rec.Code != nethttp.StatusBadRequest {
				t.Fatalf("status = %d, want %d", rec.Code, nethttp.StatusBadRequest)
			}
			if env.Error == nil || env.Error.Code != "VALIDATION_ERROR" || !strings.HasPrefix(env.Error.Message, "user_id:") {
				t.Fatalf("error = %+v, want a user_id VALIDATION_ERROR", env.Error)
			}
		})
	}
}

func TestCreateTrail_SizeLimits(t *testing.T) {
	point := `[6.1294, 45.8992], `
	tooManyPoints := `{"type": "LineString", "coordinates": [` + strings.Repeat(point, 50000) + `[6.1301, 45.9004]]}`

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
		wantMsg    string
	}{
		{
			"path over 50,000 points",
			strings.Replace(createTrailBody, `{"type": "LineString", "coordinates": [[6.1294, 45.8992], [6.1301, 45.9004]]}`, tooManyPoints, 1),
			nethttp.StatusBadRequest, "VALIDATION_ERROR", "coordinates: must be at most 50000",
		},
		{
			"description over 2,000 characters",
			strings.Replace(createTrailBody, `"Boucle autour du lac"`, `"`+strings.Repeat("a", 2001)+`"`, 1),
			nethttp.StatusBadRequest, "VALIDATION_ERROR", "description: must be at most 2000 characters",
		},
		{
			"body over 5 MB",
			strings.Replace(createTrailBody, `"Boucle autour du lac"`, `"`+strings.Repeat("a", maxTrailBodyBytes)+`"`, 1),
			nethttp.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "request body must be at most 5242880 bytes",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &fakeTrailService{createFn: func(context.Context, trail.Trail) (trail.Trail, error) {
				t.Fatal("the service must not be called")
				return trail.Trail{}, nil
			}}

			rec, env := serveTrail(t, svc, nethttp.MethodPost, "/api/v1/trails", tt.body)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if env.Error == nil || env.Error.Code != tt.wantCode || !strings.Contains(env.Error.Message, tt.wantMsg) {
				t.Fatalf("error = %+v, want %s containing %q", env.Error, tt.wantCode, tt.wantMsg)
			}
		})
	}
}

func TestCreateTrail_AcceptsMaxPoints(t *testing.T) {
	var received trail.Trail
	path := `{"type": "LineString", "coordinates": [` + strings.Repeat(`[6.1294, 45.8992, 1200.5], `, 49999) + `[6.1301, 45.9004, 1210]]}`
	body := strings.Replace(createTrailBody, `{"type": "LineString", "coordinates": [[6.1294, 45.8992], [6.1301, 45.9004]]}`, path, 1)

	rec, _ := serveTrail(t, &fakeTrailService{createFn: echoCreate(&received)}, nethttp.MethodPost, "/api/v1/trails", body)

	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, nethttp.StatusCreated, rec.Body.String()[:200])
	}
	if len(received.Path) != 50000 {
		t.Fatalf("path has %d points, want 50000", len(received.Path))
	}
}

func TestCreateTrail_LocationAndCover(t *testing.T) {
	var received trail.Trail
	coverID := "33333333-3333-4333-8333-333333333333"
	body := strings.Replace(createTrailBody, `"name": "Tour du lac",`, `"name": "Tour du lac", "location": "Annecy", "cover_photo_id": "`+coverID+`",`, 1)

	rec, _ := serveTrail(t, &fakeTrailService{createFn: echoCreate(&received)}, nethttp.MethodPost, "/api/v1/trails", body)

	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("status = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	if received.Location == nil || *received.Location != "Annecy" || received.Cover == nil || received.Cover.ID != coverID {
		t.Fatalf("location = %v, cover = %+v", received.Location, received.Cover)
	}

	for name, field := range map[string]string{
		"location over 200 characters": `"location": "` + strings.Repeat("a", 201) + `",`,
		"cover not a uuid":             `"cover_photo_id": "cover",`,
	} {
		t.Run(name, func(t *testing.T) {
			bad := strings.Replace(createTrailBody, `"name": "Tour du lac",`, `"name": "Tour du lac", `+field, 1)
			rec, env := serveTrail(t, &fakeTrailService{}, nethttp.MethodPost, "/api/v1/trails", bad)
			if rec.Code != nethttp.StatusBadRequest || env.Error == nil || env.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("status = %d, error = %+v, want 400", rec.Code, env.Error)
			}
		})
	}
}

func TestGetTrail_CoverAndCreator(t *testing.T) {
	expires := time.Date(2026, 12, 2, 13, 0, 0, 0, paris)
	location, name := "Annecy", "Camille"
	enriched := sampleTrail
	enriched.Location = &location
	enriched.Cover = &trail.Photo{ID: "c-1", URL: "https://storage.test/c", URLExpiresAt: expires}
	enriched.Creator = &trail.Creator{ID: sampleUserID, DisplayName: &name}
	svc := &fakeTrailService{getFn: func(context.Context, string, string) (trail.Trail, error) { return enriched, nil }}

	rec, env := serveTrail(t, svc, nethttp.MethodGet, "/api/v1/trails/trail-1", "")

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	data := decodeData(t, env)
	cover, _ := data["cover_photo"].(map[string]any)
	creator, _ := data["creator"].(map[string]any)
	if data["location"] != "Annecy" || cover["url"] != "https://storage.test/c" || cover["url_expires_at"] != "2026-12-02T11:00:00Z" {
		t.Fatalf("location = %v, cover = %v", data["location"], cover)
	}
	if creator["id"] != sampleUserID || creator["display_name"] != "Camille" || creator["avatar_url"] != nil {
		t.Fatalf("creator = %v", creator)
	}

	rec, env = serveTrail(t, &fakeTrailService{getFn: func(context.Context, string, string) (trail.Trail, error) { return sampleTrail, nil }}, nethttp.MethodGet, "/api/v1/trails/trail-1", "")
	if data := decodeData(t, env); rec.Code != nethttp.StatusOK || data["cover_photo"] != nil || data["creator"] != nil || data["location"] != nil {
		t.Fatalf("plain trail = %v, want null cover, creator and location", data)
	}
}

func TestTrailWaypoints(t *testing.T) {
	desc := "Vue sur le lac"
	svc := &fakeTrailService{wpFn: func(_ context.Context, viewerID, id string) ([]trail.Waypoint, error) {
		if viewerID != sampleUserID || id != "trail-1" {
			t.Errorf("Waypoints(%q, %q)", viewerID, id)
		}
		return []trail.Waypoint{{
			ID: "w-1", Label: "Belvédère", Description: &desc, Order: 0,
			Location:  trail.Coordinate{Longitude: 6.13, Latitude: 45.9},
			Photo:     &trail.Photo{ID: "p-1", URL: "https://storage.test/p"},
			CreatedAt: createdAt,
		}}, nil
	}}

	rec, env := serveTrail(t, svc, nethttp.MethodGet, "/api/v1/trails/trail-1/waypoints", "")

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	var items []map[string]any
	if err := json.Unmarshal(env.Data, &items); err != nil || len(items) != 1 {
		t.Fatalf("data = %s (err %v)", env.Data, err)
	}
	photo, _ := items[0]["photo"].(map[string]any)
	loc, _ := items[0]["location"].(map[string]any)
	if items[0]["label"] != "Belvédère" || photo["url"] != "https://storage.test/p" || loc["latitude"] != 45.9 || items[0]["order"] != float64(0) {
		t.Fatalf("waypoint = %v", items[0])
	}

	svc = &fakeTrailService{wpFn: func(context.Context, string, string) ([]trail.Waypoint, error) { return nil, trail.ErrNotFound }}
	if rec, _ := serveTrail(t, svc, nethttp.MethodGet, "/api/v1/trails/draft/waypoints", ""); rec.Code != nethttp.StatusNotFound {
		t.Fatalf("hidden trail: status = %d, want 404", rec.Code)
	}
}

func TestAddTrailWaypoint(t *testing.T) {
	photoID := "44444444-4444-4444-8444-444444444444"
	svc := &fakeTrailService{addWpFn: func(_ context.Context, userID, id string, in trail.WaypointInput) (trail.Waypoint, error) {
		if userID != sampleUserID || id != "trail-1" || in.Label != "Belvédère" || in.PhotoID == nil || *in.PhotoID != photoID {
			t.Errorf("AddWaypoint(%q, %q, %+v)", userID, id, in)
		}
		if in.Location != (trail.Coordinate{Longitude: 0, Latitude: 45.9}) {
			t.Errorf("location = %+v", in.Location)
		}
		return trail.Waypoint{ID: "w-1", Label: in.Label, Location: in.Location, CreatedAt: createdAt}, nil
	}}

	rec, _ := serveTrail(t, svc, nethttp.MethodPost, "/api/v1/trails/trail-1/waypoints",
		`{"label": "Belvédère", "location": {"longitude": 0, "latitude": 45.9}, "photo_id": "`+photoID+`"}`)
	if rec.Code != nethttp.StatusCreated {
		t.Fatalf("status = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}

	for name, body := range map[string]string{
		"missing label":    `{"location": {"longitude": 6, "latitude": 45}}`,
		"missing location": `{"label": "x"}`,
		"photo not a uuid": `{"label": "x", "location": {"longitude": 6, "latitude": 45}, "photo_id": "p"}`,
	} {
		rec, _ := serveTrail(t, &fakeTrailService{}, nethttp.MethodPost, "/api/v1/trails/trail-1/waypoints", body)
		if rec.Code != nethttp.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, rec.Code)
		}
	}

	svc = &fakeTrailService{addWpFn: func(context.Context, string, string, trail.WaypointInput) (trail.Waypoint, error) {
		return trail.Waypoint{}, trail.ErrNotCreator
	}}
	rec, env := serveTrail(t, svc, nethttp.MethodPost, "/api/v1/trails/trail-1/waypoints", `{"label": "x", "location": {"longitude": 6, "latitude": 45}}`)
	if rec.Code != nethttp.StatusForbidden || env.Error == nil || env.Error.Code != "FORBIDDEN" {
		t.Fatalf("not the creator: status = %d, error = %+v, want 403", rec.Code, env.Error)
	}
}
