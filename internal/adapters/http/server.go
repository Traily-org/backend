// Package http exposes the Traily REST API over HTTP using gin.
package http

import (
	"errors"
	"fmt"
	nethttp "net/http"

	"github.com/gin-gonic/gin"

	"github.com/traily-org/server/internal/adapters/http/middleware"
	"github.com/traily-org/server/internal/adapters/http/response"
	"github.com/traily-org/server/internal/pkg/apperror"
)

// maxTrailBodyBytes caps the body of POST /trails and
// PUT /trail-sessions/:id. A path of 50,000 points
// with altitudes takes about 2.5 MB of JSON.
const maxTrailBodyBytes = 5 << 20

// codeMethodNotAllowed is the error code returned for 405 responses.
const codeMethodNotAllowed apperror.Code = "METHOD_NOT_ALLOWED"

// UserRoutes are the /users endpoints.
type UserRoutes interface {
	Get(c *gin.Context)
	GetMe(c *gin.Context)
	UpdateMe(c *gin.Context)
	DeleteMe(c *gin.Context)
}

// AuthRoutes are the /auth endpoints.
type AuthRoutes interface {
	Register(c *gin.Context)
	Login(c *gin.Context)
	Refresh(c *gin.Context)
	Logout(c *gin.Context)
}

// ModerationRoutes are the /moderation endpoints.
type ModerationRoutes interface {
	BanUser(c *gin.Context)
	GetBan(c *gin.Context)
	LiftBan(c *gin.Context)
}

// ReportRoutes are the report endpoints: POST /reports for signed-in users
// and /moderation/reports for moderators.
type ReportRoutes interface {
	Create(c *gin.Context)
	Get(c *gin.Context)
	List(c *gin.Context)
	Update(c *gin.Context)
	Delete(c *gin.Context)
}

// PhotoRoutes are the /photos endpoints.
type PhotoRoutes interface {
	RequestUpload(c *gin.Context)
	Confirm(c *gin.Context)
}

// TrailRoutes are the /trails endpoints.
type TrailRoutes interface {
	Get(c *gin.Context)
	ListByUser(c *gin.Context)
	Create(c *gin.Context)
}

// SpeciesRoutes are the /species endpoints.
type SpeciesRoutes interface {
	List(c *gin.Context)
	Get(c *gin.Context)
}

// ObservationRoutes are the /observations endpoints and
// GET /users/me/observations.
type ObservationRoutes interface {
	Create(c *gin.Context)
	Get(c *gin.Context)
	ListMine(c *gin.Context)
	Update(c *gin.Context)
	Delete(c *gin.Context)
}

// TrailSessionRoutes are the /trail-sessions endpoints and
// GET /users/me/trail-sessions.
type TrailSessionRoutes interface {
	Save(c *gin.Context)
	Get(c *gin.Context)
	ListMine(c *gin.Context)
	Update(c *gin.Context)
	Delete(c *gin.Context)
}

// Deps are the handlers and middlewares the server is built from.
type Deps struct {
	Users UserRoutes
	Auth  AuthRoutes
	// Moderation serves /moderation. Nil leaves those routes out.
	Moderation ModerationRoutes
	// Reports serves POST /reports and GET /moderation/reports. Nil leaves
	// those routes out.
	Reports ReportRoutes
	// Photos serves /photos. Nil leaves those routes out.
	Photos PhotoRoutes
	// Trails serves /trails. Nil leaves those routes out.
	Trails TrailRoutes
	// Species serves /species. Nil leaves those routes out.
	Species SpeciesRoutes
	// Observations serves /observations and GET /users/me/observations. Nil
	// leaves those routes out.
	Observations ObservationRoutes
	// TrailSessions serves /trail-sessions and GET /users/me/trail-sessions.
	// Nil leaves those routes out.
	TrailSessions TrailSessionRoutes
	// ReportRateLimit throttles POST /reports. Nil means no limit.
	ReportRateLimit gin.HandlerFunc
	// Authenticate rejects requests without a valid access token.
	Authenticate gin.HandlerFunc
	// RejectBanned runs after Authenticate on every authenticated route but
	// DELETE /users/me and rejects banned users, whose access tokens are
	// still signed. Nil checks no ban.
	RejectBanned gin.HandlerFunc
	// RequireModerator rejects authenticated users who are neither moderator
	// nor admin. It guards /moderation and must be set with Moderation.
	RequireModerator gin.HandlerFunc
	// RequireAdmin rejects authenticated users who are not admin. It guards
	// admin-only endpoints such as DELETE /moderation/reports/:id.
	RequireAdmin gin.HandlerFunc
	// AuthRateLimit throttles /auth/register and /auth/login, the endpoints
	// exposed to credential guessing.
	AuthRateLimit gin.HandlerFunc
	// SessionRateLimit throttles /auth/refresh and /auth/logout, called by
	// every signed-in client. Nil means no limit.
	SessionRateLimit gin.HandlerFunc
	// TrustedProxies lists the proxies whose X-Forwarded-For header is
	// trusted to find the client IP. Empty means none: the client IP is the
	// direct peer, so clients cannot spoof it to bypass the rate limit.
	TrustedProxies []string
	// CORS answers browser origins (web build in development). Nil means no
	// CORS headers.
	CORS gin.HandlerFunc
}

// Server is the HTTP server of the API.
type Server struct {
	router *gin.Engine
	deps   Deps
}

// NewServer builds a Server with its middlewares and routes registered.
// It fails if a trusted proxy is not a valid IP or CIDR, or if moderation
// routes are given without their guards.
func NewServer(deps Deps) (*Server, error) {
	if (deps.Moderation != nil || deps.Reports != nil) && (deps.Authenticate == nil || deps.RequireModerator == nil) {
		// Fail closed: the moderation and report routes must never be served
		// unguarded.
		return nil, errors.New("moderation and report routes need Authenticate and RequireModerator")
	}
	if deps.Reports != nil && deps.RequireAdmin == nil {
		// Fail closed: report deletion is restricted to admins.
		return nil, errors.New("report routes need RequireAdmin")
	}
	if deps.Photos != nil && deps.Authenticate == nil {
		return nil, errors.New("photo routes need Authenticate")
	}
	if deps.Trails != nil && deps.Authenticate == nil {
		return nil, errors.New("trail routes need Authenticate")
	}
	if deps.Species != nil && deps.Authenticate == nil {
		return nil, errors.New("species routes need Authenticate")
	}
	if deps.Observations != nil && deps.Authenticate == nil {
		return nil, errors.New("observation routes need Authenticate")
	}
	if deps.TrailSessions != nil && deps.Authenticate == nil {
		return nil, errors.New("trail session routes need Authenticate")
	}

	router := gin.New()
	if err := router.SetTrustedProxies(deps.TrustedProxies); err != nil {
		return nil, fmt.Errorf("set trusted proxies: %w", err)
	}
	router.HandleMethodNotAllowed = true
	router.Use(gin.Logger(), recovery(), orNext(deps.CORS))
	router.NoRoute(func(c *gin.Context) {
		response.Error(c, apperror.NotFound("route not found"))
	})
	router.NoMethod(func(c *gin.Context) {
		response.WriteError(c, nethttp.StatusMethodNotAllowed, codeMethodNotAllowed, "method not allowed")
	})

	s := &Server{
		router: router,
		deps:   deps,
	}
	s.registerRoutes()
	return s, nil
}

// Handler returns the underlying http.Handler, mainly for tests.
func (s *Server) Handler() nethttp.Handler {
	return s.router
}

// Run starts listening on the given port and blocks until the server stops.
func (s *Server) Run(port string) error {
	return s.router.Run(fmt.Sprintf(":%s", port))
}

func (s *Server) registerRoutes() {
	api := s.router.Group("/api")
	v1 := api.Group("/v1")

	d := s.deps

	v1.GET("/openapi.yaml", serveOpenAPISpec)

	authGroup := v1.Group("/auth")
	authGroup.POST("/register", orNext(d.AuthRateLimit), d.Auth.Register)
	authGroup.POST("/login", orNext(d.AuthRateLimit), d.Auth.Login)
	authGroup.POST("/refresh", orNext(d.SessionRateLimit), d.Auth.Refresh)
	authGroup.POST("/logout", orNext(d.SessionRateLimit), d.Auth.Logout)

	users := v1.Group("/users", d.Authenticate)
	// A banned user can still delete their account (right to erasure). Their
	// email stays banned, so this does not let them sign up again.
	users.DELETE("/me", d.Users.DeleteMe)

	activeUsers := users.Group("", orNext(d.RejectBanned))
	activeUsers.GET("/me", d.Users.GetMe)
	activeUsers.PUT("/me", d.Users.UpdateMe)
	activeUsers.GET("/:id", d.Users.Get)

	if d.Photos != nil {
		photos := v1.Group("/photos", d.Authenticate, orNext(d.RejectBanned))
		photos.POST("", d.Photos.RequestUpload)
		photos.POST("/:id/confirm", d.Photos.Confirm)
	}

	if d.Trails != nil {
		trails := v1.Group("/trails", d.Authenticate, orNext(d.RejectBanned))
		trails.GET("", d.Trails.ListByUser)
		trails.POST("", middleware.MaxBodyBytes(maxTrailBodyBytes), d.Trails.Create)
		trails.GET("/:id", d.Trails.Get)
	}

	if d.Observations != nil {
		activeUsers.GET("/me/observations", d.Observations.ListMine)
		observations := v1.Group("/observations", d.Authenticate, orNext(d.RejectBanned))
		observations.POST("", d.Observations.Create)
		observations.GET("/:id", d.Observations.Get)
		observations.PATCH("/:id", d.Observations.Update)
		observations.DELETE("/:id", d.Observations.Delete)
	}

	if d.TrailSessions != nil {
		activeUsers.GET("/me/trail-sessions", d.TrailSessions.ListMine)
		sessions := v1.Group("/trail-sessions", d.Authenticate, orNext(d.RejectBanned))
		sessions.PUT("/:id", middleware.MaxBodyBytes(maxTrailBodyBytes), d.TrailSessions.Save)
		sessions.GET("/:id", d.TrailSessions.Get)
		sessions.PATCH("/:id", d.TrailSessions.Update)
		sessions.DELETE("/:id", d.TrailSessions.Delete)
	}

	if d.Species != nil {
		speciesGroup := v1.Group("/species", d.Authenticate, orNext(d.RejectBanned))
		speciesGroup.GET("", d.Species.List)
		speciesGroup.GET("/:id", d.Species.Get)
	}

	if d.Reports != nil {
		reports := v1.Group("/reports", d.Authenticate, orNext(d.RejectBanned), orNext(d.ReportRateLimit))
		reports.POST("", d.Reports.Create)
	}

	if d.Moderation != nil || d.Reports != nil {
		moderation := v1.Group("/moderation", d.Authenticate, orNext(d.RejectBanned), d.RequireModerator)
		if d.Moderation != nil {
			moderation.POST("/users/:id/ban", d.Moderation.BanUser)
			moderation.GET("/users/:id/ban", d.Moderation.GetBan)
			moderation.DELETE("/users/:id/ban", d.Moderation.LiftBan)
		}
		if d.Reports != nil {
			moderation.GET("/reports", d.Reports.List)
			moderation.GET("/reports/:id", d.Reports.Get)
			moderation.PUT("/reports/:id", d.Reports.Update)
			moderation.DELETE("/reports/:id", d.RequireAdmin, d.Reports.Delete)
		}
	}
}

// recovery returns a middleware that turns panics into a 500 response using
// the error envelope. The panic value is logged, never sent to the client.
func recovery() gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered any) {
		response.Error(c, apperror.Internal(fmt.Errorf("panic recovered: %v", recovered)))
	})
}

// orNext returns h, or a middleware that does nothing when h is nil.
func orNext(h gin.HandlerFunc) gin.HandlerFunc {
	if h == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return h
}
