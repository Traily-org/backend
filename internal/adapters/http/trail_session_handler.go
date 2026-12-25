package http

import (
	"context"
	nethttp "net/http"

	"github.com/gin-gonic/gin"

	"github.com/traily-org/server/internal/adapters/http/middleware"
	"github.com/traily-org/server/internal/adapters/http/response"
	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/trailsession"
)

// trailSessionService is the subset of the trail session service used by
// TrailSessionHandler.
type trailSessionService interface {
	Save(ctx context.Context, r trailsession.Recording) (trailsession.Session, bool, error)
	Get(ctx context.Context, viewerID, id string) (trailsession.Session, error)
	ListMine(ctx context.Context, userID string, limit, offset int) (trailsession.Page, error)
	Update(ctx context.Context, userID, id string, changes trailsession.Changes) (trailsession.Session, error)
	Delete(ctx context.Context, userID, id string) error
}

// TrailSessionHandler serves /trail-sessions and GET /users/me/trail-sessions.
type TrailSessionHandler struct {
	service trailSessionService
}

// NewTrailSessionHandler returns a TrailSessionHandler backed by service.
func NewTrailSessionHandler(service trailSessionService) *TrailSessionHandler {
	return &TrailSessionHandler{service: service}
}

// Save handles PUT /trail-sessions/:id: the phone creates the session when
// the hike starts and completes it when it ends. It can be sent again.
func (h *TrailSessionHandler) Save(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	var req saveTrailSessionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	rec := trailsession.Recording{
		ID:                  c.Param("id"),
		UserID:              userID,
		TrailID:             req.TrailID,
		StartedAt:           *req.StartedAt,
		EndedAt:             req.EndedAt,
		DistanceMeters:      req.DistanceMeters,
		MovingTimeSeconds:   req.MovingTimeSeconds,
		ElevationGainMeters: req.ElevationGainMeters,
		ElevationLossMeters: req.ElevationLossMeters,
		Note:                req.Note,
		Visibility:          observation.Visibility(req.Visibility),
	}
	if req.Path != nil {
		rec.Path = req.Path.path()
	}
	s, created, err := h.service.Save(c.Request.Context(), rec)
	if err != nil {
		response.Error(c, err)
		return
	}

	status := nethttp.StatusOK
	if created {
		status = nethttp.StatusCreated
	}
	response.JSON(c, status, newTrailSessionResponse(s))
}

// Get handles GET /trail-sessions/:id, with the recorded path.
func (h *TrailSessionHandler) Get(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	s, err := h.service.Get(c.Request.Context(), userID, c.Param("id"))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.JSON(c, nethttp.StatusOK, newTrailSessionDetailResponse(s))
}

// ListMine handles GET /users/me/trail-sessions: the history of the
// authenticated user, most recently started first, without the paths.
func (h *TrailSessionHandler) ListMine(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	var q listTrailSessionsQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		response.BindError(c, err)
		return
	}
	var limit, offset int
	if q.Limit != nil {
		limit = *q.Limit
	}
	if q.Offset != nil {
		offset = *q.Offset
	}

	page, err := h.service.ListMine(c.Request.Context(), userID, limit, offset)
	if err != nil {
		response.Error(c, err)
		return
	}

	items := make([]trailSessionResponse, len(page.Items))
	for i, s := range page.Items {
		items[i] = newTrailSessionResponse(s)
	}
	response.JSON(c, nethttp.StatusOK, trailSessionListResponse{Items: items, Total: page.Total, Limit: page.Limit, Offset: page.Offset})
}

// Update handles PATCH /trail-sessions/:id: the owner changes the note or
// the visibility.
func (h *TrailSessionHandler) Update(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	var req updateTrailSessionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	changes := trailsession.Changes{Note: req.Note}
	if req.Visibility != nil {
		v := observation.Visibility(*req.Visibility)
		changes.Visibility = &v
	}
	s, err := h.service.Update(c.Request.Context(), userID, c.Param("id"), changes)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.JSON(c, nethttp.StatusOK, newTrailSessionResponse(s))
}

// Delete handles DELETE /trail-sessions/:id. The observations made during
// the hike are kept.
func (h *TrailSessionHandler) Delete(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	if err := h.service.Delete(c.Request.Context(), userID, c.Param("id")); err != nil {
		response.Error(c, err)
		return
	}

	response.NoContent(c)
}
