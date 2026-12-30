package speciesref_test

import (
	"slices"
	"testing"

	"github.com/traily-org/server/internal/domain/species"
	"github.com/traily-org/server/internal/speciesref"
)

func TestEmbedded_IsValid(t *testing.T) {
	refs, err := speciesref.Embedded()
	if err != nil {
		t.Fatalf("Embedded() error = %v", err)
	}
	if len(refs) < 700 {
		t.Errorf("the list has %d plants, want at least 700", len(refs))
	}
	for _, r := range refs {
		if r.Category != species.CategoryFlora {
			t.Errorf("%s is %s: the list only holds plants", r.ScientificName, r.Category)
		}
	}

	included := speciesref.Included()
	if len(included) < 10 {
		t.Errorf("Included() = %q, want at least the 10 plants of the IA sample", included)
	}
	for _, name := range included {
		if !slices.ContainsFunc(refs, func(r species.Reference) bool { return r.ScientificName == name }) {
			t.Errorf("%s is in include.txt but not in species.csv: run task species:fetch", name)
		}
	}
}
