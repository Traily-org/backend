package http

import (
	"context"
	nethttp "net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/traily-org/server/internal/adapters/http/middleware"
	"github.com/traily-org/server/internal/adapters/http/response"
	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/species"
)

// observationService is the subset of the observation service used by
// ObservationHandler.
type observationService interface {
	Create(ctx context.Context, in observation.CreateInput) (observation.Observation, error)
	Get(ctx context.Context, viewerID, id string) (observation.Observation, error)
	ListMine(ctx context.Context, userID string, f observation.Filter) (observation.Page, error)
	Update(ctx context.Context, userID, id string, changes observation.Changes) (observation.Observation, error)
	Delete(ctx context.Context, userID, id string) error
}

// ObservationHandler serves /observations and GET /users/me/observations.
type ObservationHandler struct {
	service observationService
}

// NewObservationHandler returns an ObservationHandler backed by service.
func NewObservationHandler(service observationService) *ObservationHandler {
	return &ObservationHandler{service: service}
}

// Create handles POST /observations: the authenticated user records a
// species seen in one of their confirmed photos.
func (h *ObservationHandler) Create(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	var req createObservationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	in := observation.CreateInput{
		UserID:         userID,
		PhotoID:        req.PhotoID,
		Species:        speciesRef(req.SpeciesID, req.ScientificName),
		Location:       observation.Coordinate{Longitude: *req.Location.Longitude, Latitude: *req.Location.Latitude},
		AltitudeMeters: req.AltitudeMeters,
		Confidence:     req.Confidence,
		TrailID:        req.TrailID,
		ObservedAt:     req.ObservedAt,
		Visibility:     observation.Visibility(req.Visibility),
	}
	o, err := h.service.Create(c.Request.Context(), in)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.JSON(c, nethttp.StatusCreated, newObservationResponse(o))
}

// Get handles GET /observations/:id. An observation that is not public is
// only visible to its author.
func (h *ObservationHandler) Get(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	o, err := h.service.Get(c.Request.Context(), userID, c.Param("id"))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.JSON(c, nethttp.StatusOK, newObservationResponse(o))
}

// ListMine handles GET /users/me/observations: the observations of the
// authenticated user, most recently observed first, optionally of one
// category of species (flora for the herbarium, fauna and insects for the
// bestiary).
func (h *ObservationHandler) ListMine(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	var q listObservationsQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		response.BindError(c, err)
		return
	}

	var filter observation.Filter
	if q.Category != "" {
		category := species.Category(q.Category)
		filter.Category = &category
	}
	if q.Limit != nil {
		filter.Limit = *q.Limit
	}
	if q.Offset != nil {
		filter.Offset = *q.Offset
	}

	page, err := h.service.ListMine(c.Request.Context(), userID, filter)
	if err != nil {
		response.Error(c, err)
		return
	}

	items := make([]observationResponse, len(page.Items))
	for i, o := range page.Items {
		items[i] = newObservationResponse(o)
	}
	response.JSON(c, nethttp.StatusOK, observationListResponse{Items: items, Total: page.Total, Limit: page.Limit, Offset: page.Offset})
}

// Update handles PATCH /observations/:id: the author changes the species or
// the visibility.
func (h *ObservationHandler) Update(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	var req updateObservationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	changes := observation.Changes{Species: speciesRef(req.SpeciesID, req.ScientificName)}
	if req.Visibility != nil {
		v := observation.Visibility(*req.Visibility)
		changes.Visibility = &v
	}
	o, err := h.service.Update(c.Request.Context(), userID, c.Param("id"), changes)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.JSON(c, nethttp.StatusOK, newObservationResponse(o))
}

// Delete handles DELETE /observations/:id. The photo is kept.
func (h *ObservationHandler) Delete(c *gin.Context) {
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

// speciesRef returns the species a request designates, or nil when it
// designates none. The service rejects a request that gives both.
func speciesRef(id, scientificName *string) *observation.SpeciesRef {
	if id == nil && scientificName == nil {
		return nil
	}
	ref := &observation.SpeciesRef{}
	if id != nil {
		ref.ID = *id
	}
	if scientificName != nil {
		ref.ScientificName = *scientificName
	}
	return ref
}

// locationRequest is a WGS 84 position. Pointers tell a missing coordinate
// from 0.
type locationRequest struct {
	Longitude *float64 `json:"longitude" binding:"required"`
	Latitude  *float64 `json:"latitude" binding:"required"`
}

// createObservationRequest is the payload of POST /observations. The species
// is given by species_id or by scientific_name, as the identification
// answers, or not at all when unknown.
type createObservationRequest struct {
	PhotoID        string           `json:"photo_id" binding:"required,uuid"`
	SpeciesID      *string          `json:"species_id" binding:"omitempty,uuid"`
	ScientificName *string          `json:"scientific_name" binding:"omitempty,max=200"`
	Location       *locationRequest `json:"location" binding:"required"`
	AltitudeMeters *float64         `json:"altitude_meters"`
	Confidence     *float64         `json:"confidence"`
	TrailID        *string          `json:"trail_id" binding:"omitempty,uuid"`
	ObservedAt     *time.Time       `json:"observed_at"`
	Visibility     string           `json:"visibility" binding:"omitempty,oneof=private friends public"`
}

// updateObservationRequest is the payload of PATCH /observations/:id.
// Omitted fields are left as they are.
type updateObservationRequest struct {
	SpeciesID      *string `json:"species_id" binding:"omitempty,uuid"`
	ScientificName *string `json:"scientific_name" binding:"omitempty,max=200"`
	Visibility     *string `json:"visibility" binding:"omitempty,oneof=private friends public"`
}

// listObservationsQuery is the query string of GET /users/me/observations.
type listObservationsQuery struct {
	Category string `form:"category" binding:"omitempty,oneof=flora fauna insect"`
	// Pointers tell an omitted value from an explicit 0, which limit rejects.
	Limit  *int `form:"limit" binding:"omitempty,min=1,max=100"`
	Offset *int `form:"offset" binding:"omitempty,min=0"`
}

// observationSpeciesResponse is what an observation shows of its species.
type observationSpeciesResponse struct {
	ID             string `json:"id"`
	ScientificName string `json:"scientific_name"`
	CommonName     string `json:"common_name"`
	Category       string `json:"category"`
}

// locationResponse is a WGS 84 position.
type locationResponse struct {
	Longitude float64 `json:"longitude"`
	Latitude  float64 `json:"latitude"`
}

// observationResponse is the representation of an observation. Dates are
// UTC; species is null until the species is known.
type observationResponse struct {
	ID               string                      `json:"id"`
	UserID           string                      `json:"user_id"`
	Species          *observationSpeciesResponse `json:"species"`
	PhotoID          *string                     `json:"photo_id"`
	TrailID          *string                     `json:"trail_id"`
	Location         locationResponse            `json:"location"`
	AltitudeMeters   *float64                    `json:"altitude_meters"`
	Confidence       *float64                    `json:"confidence"`
	ValidationStatus string                      `json:"validation_status"`
	Visibility       string                      `json:"visibility"`
	ObservedAt       time.Time                   `json:"observed_at"`
	CreatedAt        time.Time                   `json:"created_at"`
	UpdatedAt        time.Time                   `json:"updated_at"`
}

func newObservationResponse(o observation.Observation) observationResponse {
	resp := observationResponse{
		ID:               o.ID,
		UserID:           o.UserID,
		PhotoID:          o.PhotoID,
		TrailID:          o.TrailID,
		Location:         locationResponse{Longitude: o.Location.Longitude, Latitude: o.Location.Latitude},
		AltitudeMeters:   o.AltitudeMeters,
		Confidence:       o.Confidence,
		ValidationStatus: string(o.ValidationStatus),
		Visibility:       string(o.Visibility),
		ObservedAt:       o.ObservedAt.UTC(),
		CreatedAt:        o.CreatedAt.UTC(),
		UpdatedAt:        o.UpdatedAt.UTC(),
	}
	if o.Species != nil {
		resp.Species = &observationSpeciesResponse{
			ID:             o.Species.ID,
			ScientificName: o.Species.ScientificName,
			CommonName:     o.Species.CommonName,
			Category:       string(o.Species.Category),
		}
	}
	return resp
}

// observationListResponse is a page of observations with the total number
// of matches.
type observationListResponse struct {
	Items  []observationResponse `json:"items"`
	Total  int                   `json:"total"`
	Limit  int                   `json:"limit"`
	Offset int                   `json:"offset"`
}
