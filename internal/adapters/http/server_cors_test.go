package http

import (
	nethttp "net/http"
	"net/http/httptest"
	"testing"

	"github.com/traily-org/server/internal/adapters/http/middleware"
)

// TestServer_CORSPreflight_IsAnsweredBeforeRouting checks that the API, not
// only the middleware, answers a browser preflight: without CORS running
// before routing, OPTIONS would get the router's 405.
func TestServer_CORSPreflight_IsAnsweredBeforeRouting(t *testing.T) {
	srv, err := NewServer(Deps{
		Users:        NewUserHandler(&fakeUserService{}),
		Auth:         noopAuthRoutes{},
		Authenticate: testAuthenticate,
		CORS:         middleware.CORS([]string{"http://localhost:8081"}),
	})
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	for _, path := range []string{"/api/v1/auth/login", "/api/v1/users/me"} {
		req := httptest.NewRequest(nethttp.MethodOptions, path, nil)
		req.Header.Set("Origin", "http://localhost:8081")
		req.Header.Set("Access-Control-Request-Method", nethttp.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)

		if rec.Code != nethttp.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:8081" {
			t.Errorf("%s: preflight = %d %v, want 204 with the origin allowed", path, rec.Code, rec.Header())
		}
	}
}

func TestServer_WithoutCORS_SendsNoCORSHeader(t *testing.T) {
	srv, err := NewServer(Deps{
		Users:        NewUserHandler(&fakeUserService{}),
		Auth:         noopAuthRoutes{},
		Authenticate: testAuthenticate,
	})
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	req := httptest.NewRequest(nethttp.MethodOptions, "/api/v1/auth/login", nil)
	req.Header.Set("Origin", "http://localhost:8081")
	req.Header.Set("Access-Control-Request-Method", nethttp.MethodPost)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("a server without CORS must not allow any origin")
	}
}
