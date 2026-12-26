package species_test

import (
	"testing"

	"github.com/traily-org/server/internal/domain/species"
)

func validReference() species.Reference {
	return species.Reference{
		ScientificName: "Quercus robur",
		CommonName:     "Chêne pédonculé",
		Category:       species.CategoryFlora,
		GBIFTaxonKey:   2878688,
		INPNCdNom:      116759,
	}
}

func TestReferenceValidate(t *testing.T) {
	if err := validReference().Validate(); err != nil {
		t.Fatalf("Validate() of a valid reference = %v", err)
	}

	invalid := map[string]func(*species.Reference){
		"empty scientific name": func(r *species.Reference) { r.ScientificName = " " },
		"empty common name":     func(r *species.Reference) { r.CommonName = "" },
		"unknown category":      func(r *species.Reference) { r.Category = "fungi" },
		"zero gbif key":         func(r *species.Reference) { r.GBIFTaxonKey = 0 },
		"negative cd_nom":       func(r *species.Reference) { r.INPNCdNom = -1 },
	}
	for name, change := range invalid {
		t.Run(name, func(t *testing.T) {
			r := validReference()
			change(&r)
			if err := r.Validate(); err == nil {
				t.Errorf("Validate(%+v) = nil, want an error", r)
			}
		})
	}
}
