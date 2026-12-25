package http

import (
	"time"

	"github.com/traily-org/server/internal/domain/trailsession"
)

// saveTrailSessionRequest is the payload of PUT /trail-sessions/:id: the
// start alone, then the whole session once over. The service checks which
// fields go together.
type saveTrailSessionRequest struct {
	TrailID             *string            `json:"trail_id" binding:"omitempty,uuid"`
	StartedAt           *time.Time         `json:"started_at" binding:"required"`
	EndedAt             *time.Time         `json:"ended_at"`
	DistanceMeters      *float64           `json:"distance_meters"`
	MovingTimeSeconds   *int               `json:"moving_time_seconds"`
	ElevationGainMeters *float64           `json:"elevation_gain_meters"`
	ElevationLossMeters *float64           `json:"elevation_loss_meters"`
	Path                *geoJSONLineString `json:"path"`
	Note                *string            `json:"note"`
	Visibility          string             `json:"visibility" binding:"omitempty,oneof=private friends public"`
}

// updateTrailSessionRequest is the payload of PATCH /trail-sessions/:id.
// Omitted fields are left as they are; an empty note removes it.
type updateTrailSessionRequest struct {
	Note       *string `json:"note"`
	Visibility *string `json:"visibility" binding:"omitempty,oneof=private friends public"`
}

// listTrailSessionsQuery is the query string of GET /users/me/trail-sessions.
type listTrailSessionsQuery struct {
	// Pointers tell an omitted value from an explicit 0, which limit rejects.
	Limit  *int `form:"limit" binding:"omitempty,min=1,max=100"`
	Offset *int `form:"offset" binding:"omitempty,min=0"`
}

// trailSessionResponse is a session without its path, as listed and as
// answered to a write. Dates are UTC.
type trailSessionResponse struct {
	ID                  string     `json:"id"`
	UserID              string     `json:"user_id"`
	TrailID             *string    `json:"trail_id"`
	Status              string     `json:"status"`
	StartedAt           time.Time  `json:"started_at"`
	EndedAt             *time.Time `json:"ended_at"`
	DistanceMeters      *float64   `json:"distance_meters"`
	MovingTimeSeconds   *int       `json:"moving_time_seconds"`
	ElevationGainMeters *float64   `json:"elevation_gain_meters"`
	ElevationLossMeters *float64   `json:"elevation_loss_meters"`
	Note                *string    `json:"note"`
	Visibility          string     `json:"visibility"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

func newTrailSessionResponse(s trailsession.Session) trailSessionResponse {
	resp := trailSessionResponse{
		ID:                  s.ID,
		UserID:              s.UserID,
		TrailID:             s.TrailID,
		Status:              string(s.Status()),
		StartedAt:           s.StartedAt.UTC(),
		DistanceMeters:      s.DistanceMeters,
		MovingTimeSeconds:   s.MovingTimeSeconds,
		ElevationGainMeters: s.ElevationGainMeters,
		ElevationLossMeters: s.ElevationLossMeters,
		Note:                s.Note,
		Visibility:          string(s.Visibility),
		CreatedAt:           s.CreatedAt.UTC(),
		UpdatedAt:           s.UpdatedAt.UTC(),
	}
	if s.EndedAt != nil {
		ended := s.EndedAt.UTC()
		resp.EndedAt = &ended
	}
	return resp
}

// trailSessionDetailResponse is a session with its path, null when none was
// recorded.
type trailSessionDetailResponse struct {
	trailSessionResponse
	Path *geoJSONLineString `json:"path"`
}

func newTrailSessionDetailResponse(s trailsession.Session) trailSessionDetailResponse {
	resp := trailSessionDetailResponse{trailSessionResponse: newTrailSessionResponse(s)}
	if s.Path != nil {
		line := newGeoJSONLineString(s.Path)
		resp.Path = &line
	}
	return resp
}

// trailSessionListResponse is a page of sessions with their total number.
type trailSessionListResponse struct {
	Items  []trailSessionResponse `json:"items"`
	Total  int                    `json:"total"`
	Limit  int                    `json:"limit"`
	Offset int                    `json:"offset"`
}
