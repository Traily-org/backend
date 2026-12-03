package middleware

import (
	nethttp "net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

const webOrigin = "http://localhost:8081"

func corsRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(CORS([]string{webOrigin}))
	r.GET("/ping", func(c *gin.Context) { c.Status(nethttp.StatusOK) })
	return r
}

func TestCORS_AllowedOrigin_GetsHeader(t *testing.T) {
	req := httptest.NewRequest(nethttp.MethodGet, "/ping", nil)
	req.Header.Set("Origin", webOrigin)
	rec := httptest.NewRecorder()

	corsRouter().ServeHTTP(rec, req)

	if rec.Code != nethttp.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != webOrigin {
		t.Errorf("status = %d, allow-origin = %q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}
	if got := rec.Header().Get("Access-Control-Expose-Headers"); got != "Retry-After" {
		t.Errorf("expose-headers = %q, want Retry-After readable after a 429", got)
	}
}

func TestCORS_Preflight_Returns204WithMethodsAndHeaders(t *testing.T) {
	req := httptest.NewRequest(nethttp.MethodOptions, "/ping", nil)
	req.Header.Set("Origin", webOrigin)
	rec := httptest.NewRecorder()

	corsRouter().ServeHTTP(rec, req)

	if rec.Code != nethttp.StatusNoContent || rec.Header().Get("Access-Control-Allow-Headers") == "" {
		t.Errorf("status = %d, headers = %v", rec.Code, rec.Header())
	}
}

func TestCORS_OtherOrigin_GetsNoHeader(t *testing.T) {
	req := httptest.NewRequest(nethttp.MethodGet, "/ping", nil)
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()

	corsRouter().ServeHTTP(rec, req)

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("allow-origin = %q, want none", got)
	}
}
