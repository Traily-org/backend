// Package trailsession holds the hikes people walked: when, along which
// trail, and what the phone recorded. A session is created when the hike
// starts and completed when it ends, under an ID chosen by the phone so that
// both can be sent again after a network cut.
package trailsession

import (
	"time"

	"github.com/traily-org/server/internal/domain/observation"
	"github.com/traily-org/server/internal/domain/trail"
)

// Pagination bounds of ListMine.
const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// MaxNoteLength is the longest note of a session, in characters.
const MaxNoteLength = 500

// maxClockSkew is how far in the future a date may be, to absorb the clock
// drift of a phone.
const maxClockSkew = 5 * time.Minute

// Status tells whether a hike is still going on.
type Status string

// Supported statuses.
const (
	StatusInProgress Status = "in_progress"
	StatusFinished   Status = "finished"
)

// Session is a hike walked by a user.
type Session struct {
	ID     string
	UserID string
	// TrailID is the trail followed, nil for a free hike or once the trail
	// is deleted.
	TrailID   *string
	StartedAt time.Time
	// EndedAt is nil while the hike goes on.
	EndedAt *time.Time
	// DistanceMeters and MovingTimeSeconds are set once the hike is over.
	DistanceMeters    *float64
	MovingTimeSeconds *int
	// ElevationGainMeters and ElevationLossMeters are nil when the phone did
	// not measure them.
	ElevationGainMeters *float64
	ElevationLossMeters *float64
	// Path is the recorded track. It is nil when the GPS gave none, and left
	// out of the lists.
	Path       []trail.Coordinate
	Note       *string
	Visibility observation.Visibility
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Status is finished once the session has an end.
func (s Session) Status() Status {
	if s.EndedAt == nil {
		return StatusInProgress
	}
	return StatusFinished
}

// VisibleTo reports whether viewerID can see s: its owner always, anyone else
// only when it is finished and public, so that nobody can follow a hiker.
func (s Session) VisibleTo(viewerID string) bool {
	return s.UserID == viewerID ||
		(s.Status() == StatusFinished && s.Visibility == observation.VisibilityPublic)
}

// Recording is what the phone sends of a hike: its start alone, then the
// whole of it once over.
type Recording struct {
	ID        string
	UserID    string
	TrailID   *string
	StartedAt time.Time
	// EndedAt ends the session. The fields below are only given with it.
	EndedAt             *time.Time
	DistanceMeters      *float64
	MovingTimeSeconds   *int
	ElevationGainMeters *float64
	ElevationLossMeters *float64
	Path                []trail.Coordinate
	Note                *string
	// Visibility is private when never given.
	Visibility observation.Visibility
}

// hasResults reports whether r carries a field reserved to the end.
func (r Recording) hasResults() bool {
	return r.DistanceMeters != nil || r.MovingTimeSeconds != nil ||
		r.ElevationGainMeters != nil || r.ElevationLossMeters != nil ||
		r.Path != nil || r.Note != nil || r.Visibility != ""
}

// Changes are the fields an owner can change on a session. Nil fields are
// left as they are; an empty note removes it.
type Changes struct {
	Note       *string
	Visibility *observation.Visibility
}

// Page is a page of sessions, most recently started first, with the total
// number of sessions of the user.
type Page struct {
	Items  []Session
	Total  int
	Limit  int
	Offset int
}
