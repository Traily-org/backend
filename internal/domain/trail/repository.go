package trail

import (
	"context"
	"time"
)

// Repository is the persistence port of the trail domain.
type Repository interface {
	GetByID(ctx context.Context, id string) (Trail, error)
	// ListByUserID returns the trails owned by userID, most recent first.
	// Unpublished trails are left out unless includeUnpublished is set.
	ListByUserID(ctx context.Context, userID string, includeUnpublished bool) ([]Trail, error)
	Create(ctx context.Context, t Trail) (Trail, error)
	// PhotoUsable reports whether photoID is a confirmed photo of userID.
	PhotoUsable(ctx context.Context, photoID, userID string) (bool, error)
	// ListWaypoints returns the points of interest of the trail, in order.
	ListWaypoints(ctx context.Context, trailID string) ([]Waypoint, error)
	// AddWaypoint appends a point of interest to the trail and returns it.
	AddWaypoint(ctx context.Context, trailID string, in WaypointInput) (Waypoint, error)
}

// PhotoSigner gives readable URLs to the photos of the private bucket.
type PhotoSigner interface {
	// PresignDownload returns a URL reading the object under key for ttl,
	// and when it expires.
	PresignDownload(ctx context.Context, key string, ttl time.Duration) (string, time.Time, error)
}
