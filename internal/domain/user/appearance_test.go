package user

import (
	"errors"
	"strings"
	"testing"

	"github.com/traily-org/server/internal/pkg/apperror"
)

func TestDefaultAppearance_IsValid(t *testing.T) {
	if err := DefaultAppearance().Validate(); err != nil {
		t.Fatalf("DefaultAppearance().Validate() = %v, want nil", err)
	}
}

func TestDefaultAppearance_ReturnsIndependentSections(t *testing.T) {
	a := DefaultAppearance()
	a.Sections[0] = "changed"
	if ProfileSections[0] == "changed" {
		t.Fatal("DefaultAppearance must not share ProfileSections")
	}
}

func TestAppearanceValidate_EmptyListsAndNoIcon_AreValid(t *testing.T) {
	a := Appearance{BannerColor: "night", BannerPattern: "none"}
	if err := a.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
}

func TestAppearanceValidate_InvalidValue_ReturnsValidationNamingTheField(t *testing.T) {
	icon := "dragon"
	tests := map[string]struct {
		change func(a *Appearance)
		field  string
	}{
		"unknown banner color":   {func(a *Appearance) { a.BannerColor = "pink" }, "banner_color"},
		"empty banner color":     {func(a *Appearance) { a.BannerColor = "" }, "banner_color"},
		"unknown banner pattern": {func(a *Appearance) { a.BannerPattern = "dots" }, "banner_pattern"},
		"unknown avatar icon":    {func(a *Appearance) { a.AvatarIcon = &icon }, "avatar_icon"},
		"unknown featured stat":  {func(a *Appearance) { a.FeaturedStats = []string{"speed"} }, "featured_stats"},
		"featured stat twice":    {func(a *Appearance) { a.FeaturedStats = []string{"points", "points"} }, "featured_stats"},
		"too many featured stats": {func(a *Appearance) {
			a.FeaturedStats = []string{"hikes", "distance", "elevation", "walking_time", "points"}
		}, "featured_stats"},
		"unknown section":      {func(a *Appearance) { a.Sections = []string{"badges"} }, "sections"},
		"section listed twice": {func(a *Appearance) { a.Sections = []string{"species", "species"} }, "sections"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			a := DefaultAppearance()
			tt.change(&a)

			err := a.Validate()

			var appErr *apperror.Error
			if !errors.As(err, &appErr) || appErr.Code != apperror.CodeValidation {
				t.Fatalf("Validate() = %v, want a validation error", err)
			}
			if !strings.HasPrefix(appErr.Message, tt.field+":") {
				t.Errorf("message = %q, want it to start with %q", appErr.Message, tt.field+":")
			}
		})
	}
}
