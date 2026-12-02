package http

import (
	"context"
	nethttp "net/http"

	"github.com/gin-gonic/gin"

	"github.com/traily-org/server/internal/adapters/http/middleware"
	"github.com/traily-org/server/internal/adapters/http/response"
	"github.com/traily-org/server/internal/domain/trail"
)

// trailService is the subset of the trail domain service used by TrailHandler.
type trailService interface {
	Get(ctx context.Context, viewerID, id string) (trail.Trail, error)
	ListByUser(ctx context.Context, viewerID, userID string) ([]trail.Trail, error)
	Create(ctx context.Context, t trail.Trail) (trail.Trail, error)
	Waypoints(ctx context.Context, viewerID, id string) ([]trail.Waypoint, error)
	AddWaypoint(ctx context.Context, userID, id string, in trail.WaypointInput) (trail.Waypoint, error)
}

// TrailHandler serves the /trails endpoints.
type TrailHandler struct {
	service trailService
}

// NewTrailHandler returns a TrailHandler backed by service.
func NewTrailHandler(service trailService) *TrailHandler {
	return &TrailHandler{service: service}
}

// Get handles GET /trails/:id. An unpublished trail is only visible to its
// owner.
func (h *TrailHandler) Get(ctx *gin.Context) {
	viewerID, ok := middleware.UserID(ctx)
	if !ok {
		response.Error(ctx, errAuthenticationRequired)
		return
	}

	t, err := h.service.Get(ctx.Request.Context(), viewerID, ctx.Param("id"))
	if err != nil {
		response.Error(ctx, err)
		return
	}

	response.JSON(ctx, nethttp.StatusOK, newTrailResponse(t))
}

// ListByUser handles GET /trails?user_id=..., returning the trails saved by
// that user, most recent first. Unpublished trails are only listed for their
// owner.
func (h *TrailHandler) ListByUser(ctx *gin.Context) {
	viewerID, ok := middleware.UserID(ctx)
	if !ok {
		response.Error(ctx, errAuthenticationRequired)
		return
	}

	var query listTrailsQuery
	if err := ctx.ShouldBindQuery(&query); err != nil {
		response.BindError(ctx, err)
		return
	}

	trails, err := h.service.ListByUser(ctx.Request.Context(), viewerID, query.UserID)
	if err != nil {
		response.Error(ctx, err)
		return
	}

	responses := make([]trailResponse, len(trails))
	for i, t := range trails {
		responses[i] = newTrailResponse(t)
	}

	response.JSON(ctx, nethttp.StatusOK, responses)
}

// Create handles POST /trails: it saves a trail owned by the authenticated
// user.
func (h *TrailHandler) Create(ctx *gin.Context) {
	ownerID, ok := middleware.UserID(ctx)
	if !ok {
		response.Error(ctx, errAuthenticationRequired)
		return
	}

	var req createTrailRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.BindError(ctx, err)
		return
	}

	t := trail.Trail{
		UserID:                   &ownerID,
		Name:                     req.Name,
		Description:              req.Description,
		Difficulty:               trail.Difficulty(req.Difficulty),
		DistanceMeters:           *req.DistanceMeters,
		ElevationGainMeters:      *req.ElevationGainMeters,
		ElevationLossMeters:      *req.ElevationLossMeters,
		EstimatedDurationSeconds: req.EstimatedDurationSeconds,
		Path:                     req.Path.path(),
		IsPublished:              true,
	}
	if req.IsPublished != nil {
		t.IsPublished = *req.IsPublished
	}
	t.Location = req.Location
	if req.CoverPhotoID != nil {
		t.Cover = &trail.Photo{ID: *req.CoverPhotoID}
	}

	created, err := h.service.Create(ctx.Request.Context(), t)
	if err != nil {
		response.Error(ctx, err)
		return
	}

	response.JSON(ctx, nethttp.StatusCreated, newTrailResponse(created))
}

// Waypoints handles GET /trails/:id/waypoints: the points of interest of the
// trail, in order. They follow the visibility of the trail.
func (h *TrailHandler) Waypoints(ctx *gin.Context) {
	viewerID, ok := middleware.UserID(ctx)
	if !ok {
		response.Error(ctx, errAuthenticationRequired)
		return
	}

	waypoints, err := h.service.Waypoints(ctx.Request.Context(), viewerID, ctx.Param("id"))
	if err != nil {
		response.Error(ctx, err)
		return
	}

	responses := make([]waypointResponse, len(waypoints))
	for i, w := range waypoints {
		responses[i] = newWaypointResponse(w)
	}
	response.JSON(ctx, nethttp.StatusOK, responses)
}

// AddWaypoint handles POST /trails/:id/waypoints: the creator of the trail
// appends a point of interest.
func (h *TrailHandler) AddWaypoint(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		response.Error(ctx, errAuthenticationRequired)
		return
	}

	var req addWaypointRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.BindError(ctx, err)
		return
	}

	w, err := h.service.AddWaypoint(ctx.Request.Context(), userID, ctx.Param("id"), trail.WaypointInput{
		Label:       req.Label,
		Description: req.Description,
		Location:    trail.Coordinate{Longitude: *req.Location.Longitude, Latitude: *req.Location.Latitude},
		PhotoID:     req.PhotoID,
	})
	if err != nil {
		response.Error(ctx, err)
		return
	}

	response.JSON(ctx, nethttp.StatusCreated, newWaypointResponse(w))
}
