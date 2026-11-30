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

	created, err := h.service.Create(ctx.Request.Context(), t)
	if err != nil {
		response.Error(ctx, err)
		return
	}

	response.JSON(ctx, nethttp.StatusCreated, newTrailResponse(created))
}
