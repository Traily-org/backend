// Package observation holds what a hiker observed: a species seen at a place
// and time, usually with the photo it was identified from. Observations fill
// the herbarium (flora) and the bestiary (fauna and insects).
package observation

import (
	"time"

	"github.com/traily-org/server/internal/domain/species"
)

// Pagination bounds of ListMine.
const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// maxClockSkew is how far in the future observed_at may be, to absorb the
// clock drift of a phone.
const maxClockSkew = 5 * time.Minute

// Visibility tells who can see an observation. It mirrors the
// visibility_level database enum.
type Visibility string

// Supported visibilities. Friends-only content is visible to its author only
// until the friendship model exists, as for reports.
const (
	VisibilityPrivate Visibility = "private"
	VisibilityFriends Visibility = "friends"
	VisibilityPublic  Visibility = "public"
)

// Valid reports whether v is a supported visibility.
func (v Visibility) Valid() bool {
	switch v {
	case VisibilityPrivate, VisibilityFriends, VisibilityPublic:
		return true
	default:
		return false
	}
}

// ValidationStatus is where an observation stands in the validation of
// contributions. It mirrors the validation_status database enum.
type ValidationStatus string

// Supported validation statuses.
const (
	StatusPending   ValidationStatus = "pending"
	StatusValidated ValidationStatus = "validated"
	StatusRejected  ValidationStatus = "rejected"
)

// Coordinate is a WGS 84 position in decimal degrees.
type Coordinate struct {
	Longitude float64
	Latitude  float64
}

// Valid reports whether c is within longitude [-180, 180] and latitude
// [-90, 90].
func (c Coordinate) Valid() bool {
	return c.Longitude >= -180 && c.Longitude <= 180 && c.Latitude >= -90 && c.Latitude <= 90
}

// SpeciesSummary is what an observation shows of its species.
type SpeciesSummary struct {
	ID             string
	ScientificName string
	CommonName     string
	Category       species.Category
}

// Observation is a species observed by a user.
type Observation struct {
	ID     string
	UserID string
	// Species is nil until the observed species is known.
	Species *SpeciesSummary
	PhotoID *string
	TrailID *string
	// TrailSessionID is the hike during which the species was seen, nil once
	// the session is deleted.
	TrailSessionID *string
	// Location is where the species was seen.
	Location       Coordinate
	AltitudeMeters *float64
	// Confidence is the score, between 0 and 1, of the identification of
	// Species.
	Confidence       *float64
	ValidationStatus ValidationStatus
	Visibility       Visibility
	ObservedAt       time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// VisibleTo reports whether viewerID can see o: its author always, anyone
// else only when it is public.
func (o Observation) VisibleTo(viewerID string) bool {
	return o.UserID == viewerID || o.Visibility == VisibilityPublic
}

// SpeciesRef designates a species of the reference, by ID or by scientific
// name, the name the species identification answers with. Exactly one is
// set.
type SpeciesRef struct {
	ID             string
	ScientificName string
}

// CreateInput describes an observation to record.
type CreateInput struct {
	UserID string
	// PhotoID is the confirmed photo of the user the species was identified
	// from.
	PhotoID string
	// Species is nil when the species is not known yet.
	Species        *SpeciesRef
	Location       Coordinate
	AltitudeMeters *float64
	Confidence     *float64
	// TrailID is the trail hiked when the species was seen, if any.
	TrailID *string
	// TrailSessionID is the hike of the user going on at that time, if any.
	TrailSessionID *string
	// ObservedAt defaults to now.
	ObservedAt *time.Time
	// Visibility defaults to VisibilityPublic.
	Visibility Visibility
}

// Changes are the fields an author can change on an observation. Nil fields
// are left as they are.
type Changes struct {
	Species    *SpeciesRef
	Visibility *Visibility
}

// Filter selects the observations returned by ListMine.
type Filter struct {
	// Category keeps the observations of a species of this category; nil
	// keeps them all, including those without a species.
	Category *species.Category
	// Limit defaults to DefaultLimit and is capped at MaxLimit.
	Limit  int
	Offset int
}

// Page is a page of observations, most recently observed first, with the
// total number of observations matching the filter.
type Page struct {
	Items  []Observation
	Total  int
	Limit  int
	Offset int
}
