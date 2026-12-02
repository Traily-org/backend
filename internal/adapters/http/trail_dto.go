package http

import (
	"time"

	"github.com/traily-org/server/internal/domain/trail"
)

// geoJSONLineString is a GeoJSON LineString: coordinates are [longitude,
// latitude] pairs. A third value (altitude) is accepted on input and ignored.
// A line has at most 50,000 points: about 14 hours of recording at one point
// per second.
type geoJSONLineString struct {
	Type        string      `json:"type" binding:"required,eq=LineString"`
	Coordinates [][]float64 `json:"coordinates" binding:"required,min=2,max=50000,dive,min=2,max=3"`
}

func newGeoJSONLineString(path []trail.Coordinate) geoJSONLineString {
	coordinates := make([][]float64, len(path))
	for i, c := range path {
		coordinates[i] = []float64{c.Longitude, c.Latitude}
	}

	return geoJSONLineString{Type: "LineString", Coordinates: coordinates}
}

func (l geoJSONLineString) path() []trail.Coordinate {
	path := make([]trail.Coordinate, len(l.Coordinates))
	for i, c := range l.Coordinates {
		path[i] = trail.Coordinate{Longitude: c[0], Latitude: c[1]}
	}

	return path
}

// trailResponse is the public representation of a trail. Dates are UTC.
type trailResponse struct {
	ID                       string            `json:"id"`
	UserID                   *string           `json:"user_id"`
	Name                     string            `json:"name"`
	Description              *string           `json:"description"`
	Difficulty               string            `json:"difficulty"`
	DistanceMeters           float64           `json:"distance_meters"`
	ElevationGainMeters      float64           `json:"elevation_gain_meters"`
	ElevationLossMeters      float64           `json:"elevation_loss_meters"`
	EstimatedDurationSeconds *int              `json:"estimated_duration_seconds"`
	Path                     geoJSONLineString `json:"path"`
	Location                 *string           `json:"location"`
	CoverPhoto               *photoURLResponse `json:"cover_photo"`
	Creator                  *creatorResponse  `json:"creator"`
	IsOfficial               bool              `json:"is_official"`
	IsPublished              bool              `json:"is_published"`
	CreatedAt                time.Time         `json:"created_at"`
	UpdatedAt                time.Time         `json:"updated_at"`
}

// photoURLResponse is a photo of a trail with a URL reading it until
// url_expires_at: the bucket is private.
type photoURLResponse struct {
	ID           string    `json:"id"`
	URL          string    `json:"url"`
	URLExpiresAt time.Time `json:"url_expires_at"`
}

func newPhotoURLResponse(p *trail.Photo) *photoURLResponse {
	if p == nil {
		return nil
	}
	return &photoURLResponse{ID: p.ID, URL: p.URL, URLExpiresAt: p.URLExpiresAt.UTC()}
}

// creatorResponse is the public identity of the user who saved a trail.
type creatorResponse struct {
	ID          string  `json:"id"`
	DisplayName *string `json:"display_name"`
	AvatarURL   *string `json:"avatar_url"`
}

// waypointResponse is a point of interest along a trail.
type waypointResponse struct {
	ID          string            `json:"id"`
	Label       string            `json:"label"`
	Description *string           `json:"description"`
	Location    locationResponse  `json:"location"`
	Order       int               `json:"order"`
	Photo       *photoURLResponse `json:"photo"`
	CreatedAt   time.Time         `json:"created_at"`
}

func newWaypointResponse(w trail.Waypoint) waypointResponse {
	return waypointResponse{
		ID:          w.ID,
		Label:       w.Label,
		Description: w.Description,
		Location:    locationResponse{Longitude: w.Location.Longitude, Latitude: w.Location.Latitude},
		Order:       w.Order,
		Photo:       newPhotoURLResponse(w.Photo),
		CreatedAt:   w.CreatedAt.UTC(),
	}
}

// addWaypointRequest is the payload of POST /trails/{id}/waypoints.
type addWaypointRequest struct {
	Label       string           `json:"label" binding:"required,max=200"`
	Description *string          `json:"description" binding:"omitempty,max=2000"`
	Location    *locationRequest `json:"location" binding:"required"`
	PhotoID     *string          `json:"photo_id" binding:"omitempty,uuid"`
}

func newTrailResponse(t trail.Trail) trailResponse {
	return trailResponse{
		ID:                       t.ID,
		UserID:                   t.UserID,
		Name:                     t.Name,
		Description:              t.Description,
		Difficulty:               string(t.Difficulty),
		DistanceMeters:           t.DistanceMeters,
		ElevationGainMeters:      t.ElevationGainMeters,
		ElevationLossMeters:      t.ElevationLossMeters,
		EstimatedDurationSeconds: t.EstimatedDurationSeconds,
		Path:                     newGeoJSONLineString(t.Path),
		Location:                 t.Location,
		CoverPhoto:               newPhotoURLResponse(t.Cover),
		Creator:                  newCreatorResponse(t.Creator),
		IsOfficial:               t.IsOfficial,
		IsPublished:              t.IsPublished,
		CreatedAt:                t.CreatedAt.UTC(),
		UpdatedAt:                t.UpdatedAt.UTC(),
	}
}

func newCreatorResponse(c *trail.Creator) *creatorResponse {
	if c == nil {
		return nil
	}
	return &creatorResponse{ID: c.ID, DisplayName: c.DisplayName, AvatarURL: c.AvatarURL}
}

// createTrailRequest is the payload of POST /trails. Metrics are pointers so
// that a missing value is rejected while an explicit 0 (e.g. no elevation
// loss) is accepted. The owner is the authenticated user and is_official is
// reserved to curated content: neither is settable by clients.
type createTrailRequest struct {
	Name                     string             `json:"name" binding:"required,max=200"`
	Description              *string            `json:"description" binding:"omitempty,max=2000"`
	Difficulty               string             `json:"difficulty" binding:"omitempty,oneof=easy moderate hard expert"`
	DistanceMeters           *float64           `json:"distance_meters" binding:"required,gte=0"`
	ElevationGainMeters      *float64           `json:"elevation_gain_meters" binding:"required,gte=0"`
	ElevationLossMeters      *float64           `json:"elevation_loss_meters" binding:"required,gte=0"`
	EstimatedDurationSeconds *int               `json:"estimated_duration_seconds" binding:"omitempty,gte=0"`
	Path                     *geoJSONLineString `json:"path" binding:"required"`
	IsPublished              *bool              `json:"is_published"`
	Location                 *string            `json:"location" binding:"omitempty,max=200"`
	CoverPhotoID             *string            `json:"cover_photo_id" binding:"omitempty,uuid"`
}

// listTrailsQuery holds the query parameters of GET /trails.
type listTrailsQuery struct {
	UserID string `form:"user_id" json:"user_id" binding:"required,uuid"`
}
