// Package trail implements the hiking trail domain: a recorded or curated
// route with its metadata, owned by a user and stored as a PostGIS line.
package trail

import "time"

// Limits of the free text of a trail and of its points of interest.
const (
	MaxLocationLength      = 200
	MaxWaypointLabel       = 200
	MaxWaypointDescription = 2000
)

// PhotoURLTTL is how long the URL of a photo returned with a trail stays
// readable.
const PhotoURLTTL = time.Hour

// Difficulty rates how demanding a trail is.
type Difficulty string

// Supported trail difficulties. They mirror the trail_difficulty database enum.
const (
	DifficultyEasy     Difficulty = "easy"
	DifficultyModerate Difficulty = "moderate"
	DifficultyHard     Difficulty = "hard"
	DifficultyExpert   Difficulty = "expert"
)

// Valid reports whether d is a supported difficulty.
func (d Difficulty) Valid() bool {
	switch d {
	case DifficultyEasy, DifficultyModerate, DifficultyHard, DifficultyExpert:
		return true
	default:
		return false
	}
}

// Coordinate is a WGS 84 position in decimal degrees.
type Coordinate struct {
	Longitude float64
	Latitude  float64
}

// Trail is a hiking trail saved by a user.
type Trail struct {
	ID     string
	UserID *string
	Name   string
	// Description is optional free text.
	Description *string
	Difficulty  Difficulty
	// DistanceMeters, ElevationGainMeters and ElevationLossMeters are never negative.
	DistanceMeters      float64
	ElevationGainMeters float64
	ElevationLossMeters float64
	// EstimatedDurationSeconds is optional.
	EstimatedDurationSeconds *int
	// Path is the ordered line of the trail, at least MinPathPoints long.
	Path []Coordinate
	// Location is the area or village the trail is in, such as "Semnoz".
	Location *string
	// Cover is the cover photo. On creation only its ID is set.
	Cover *Photo
	// Creator is the user who saved the trail, as shown to others. Nil once
	// they deleted their account. Read-only.
	Creator     *Creator
	IsOfficial  bool
	IsPublished bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Photo is a photo attached to a trail or to a point of interest.
type Photo struct {
	ID         string
	StorageKey string
	// URL reads the photo until URLExpiresAt. Empty when no signer is set.
	URL          string
	URLExpiresAt time.Time
}

// Creator is the public identity of the user who saved a trail.
type Creator struct {
	ID string
	// DisplayName is the display name of the user, or their username; nil
	// when they set neither.
	DisplayName *string
	AvatarURL   *string
}

// Waypoint is a point of interest along a trail, such as a viewpoint.
type Waypoint struct {
	ID          string
	TrailID     string
	Label       string
	Description *string
	Location    Coordinate
	// Order is the position of the point along the trail, from 0.
	Order     int
	Photo     *Photo
	CreatedAt time.Time
}

// WaypointInput describes a point of interest to add to a trail.
type WaypointInput struct {
	Label       string
	Description *string
	Location    Coordinate
	// PhotoID is a confirmed photo of the creator of the trail.
	PhotoID *string
}

// OwnedBy reports whether userID is the owner of t. A trail whose owner
// deleted their account is owned by nobody.
func (t Trail) OwnedBy(userID string) bool {
	return t.UserID != nil && userID != "" && *t.UserID == userID
}
