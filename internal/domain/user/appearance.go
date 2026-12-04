package user

import (
	"fmt"
	"slices"
	"strings"

	"github.com/traily-org/server/internal/pkg/apperror"
)

// Appearance is the look of a profile, chosen by its owner and shown to
// everyone who opens it. Values are names that the app draws, not colors nor
// images, so that the app keeps them readable in light and dark mode.
type Appearance struct {
	// BannerColor is one of BannerColors.
	BannerColor string
	// BannerPattern is one of BannerPatterns.
	BannerPattern string
	// AvatarIcon is one of AvatarIcons, shown when the user has no profile
	// picture, or nil to show their initials.
	AvatarIcon *string
	// FeaturedStats lists the statistics put forward at the top of the
	// profile, in order: up to MaxFeaturedStats distinct ProfileStats.
	FeaturedStats []string
	// Sections lists the sections shown on the profile, in order: distinct
	// ProfileSections. A section left out is hidden.
	Sections []string
}

// Values accepted in an Appearance.
var (
	BannerColors   = []string{"forest", "lake", "sunset", "alpine", "heather", "night"}
	BannerPatterns = []string{"none", "mountains", "trees", "waves", "contours"}
	AvatarIcons    = []string{
		"paw", "leaf", "tree", "mountain", "hiker", "flower", "bird",
		"rabbit", "bug", "water", "sun", "moon", "snow", "fire",
	}
	ProfileStats    = []string{"hikes", "distance", "elevation", "walking_time", "species", "points"}
	ProfileSections = []string{"highlights", "activity", "species", "recent_hikes", "collections"}
)

// MaxFeaturedStats is the number of statistics the top of a profile holds.
const MaxFeaturedStats = 4

// DefaultAppearance is the look of a profile its owner never changed. It
// matches the defaults of the users table.
func DefaultAppearance() Appearance {
	return Appearance{
		BannerColor:   "forest",
		BannerPattern: "mountains",
		FeaturedStats: []string{"hikes", "distance", "species"},
		Sections:      slices.Clone(ProfileSections),
	}
}

// Validate returns a validation error naming the first invalid field of a.
func (a Appearance) Validate() error {
	if !slices.Contains(BannerColors, a.BannerColor) {
		return invalidValue("banner_color", a.BannerColor, BannerColors)
	}
	if !slices.Contains(BannerPatterns, a.BannerPattern) {
		return invalidValue("banner_pattern", a.BannerPattern, BannerPatterns)
	}
	if a.AvatarIcon != nil && !slices.Contains(AvatarIcons, *a.AvatarIcon) {
		return invalidValue("avatar_icon", *a.AvatarIcon, AvatarIcons)
	}
	if len(a.FeaturedStats) > MaxFeaturedStats {
		return apperror.Validation(fmt.Sprintf("featured_stats: at most %d statistics", MaxFeaturedStats))
	}
	if err := validateList("featured_stats", a.FeaturedStats, ProfileStats); err != nil {
		return err
	}
	return validateList("sections", a.Sections, ProfileSections)
}

// validateList checks that values are distinct members of allowed.
func validateList(field string, values, allowed []string) error {
	for i, v := range values {
		if !slices.Contains(allowed, v) {
			return invalidValue(field, v, allowed)
		}
		if slices.Contains(values[:i], v) {
			return apperror.Validation(fmt.Sprintf("%s: %q is listed twice", field, v))
		}
	}
	return nil
}

func invalidValue(field, value string, allowed []string) error {
	return apperror.Validation(fmt.Sprintf("%s: %q is not one of %s", field, value, strings.Join(allowed, ", ")))
}
