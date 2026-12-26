package speciesref_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/traily-org/server/internal/domain/species"
	"github.com/traily-org/server/internal/infrastructure/gbif"
	"github.com/traily-org/server/internal/speciesref"
)

// fakeSource is a small GBIF: plants are listed most observed first.
type fakeSource struct {
	plants []fakePlant
	err    error
	limit  int
}

type fakePlant struct {
	key    int64
	name   string
	count  int
	taxref *gbif.TaxrefRecord // nil: not in TAXREF
	// unlisted plants are in GBIF but not among the most observed.
	unlisted bool
}

func (s *fakeSource) TopPlants(_ context.Context, limit int) ([]gbif.Count, error) {
	s.limit = limit
	var counts []gbif.Count
	for _, p := range s.plants {
		if !p.unlisted {
			counts = append(counts, gbif.Count{Key: p.key, Occurrences: p.count})
		}
	}
	return counts, nil
}

func (s *fakeSource) Taxon(_ context.Context, key int64) (gbif.Taxon, error) {
	if s.err != nil {
		return gbif.Taxon{}, s.err
	}
	for _, p := range s.plants {
		if p.key == key {
			return gbif.Taxon{Key: p.key, ScientificName: p.name}, nil
		}
	}
	return gbif.Taxon{}, gbif.ErrNotFound
}

func (s *fakeSource) MatchPlant(ctx context.Context, name string) (gbif.Taxon, error) {
	for _, p := range s.plants {
		if p.name == name {
			return s.Taxon(ctx, p.key)
		}
	}
	return gbif.Taxon{}, gbif.ErrNotFound
}

func (s *fakeSource) Taxref(_ context.Context, name string) (gbif.TaxrefRecord, error) {
	for _, p := range s.plants {
		if p.name == name && p.taxref != nil {
			return *p.taxref, nil
		}
	}
	return gbif.TaxrefRecord{}, gbif.ErrNotFound
}

func accepted(cdNom int, french string) *gbif.TaxrefRecord {
	return &gbif.TaxrefRecord{CdNom: cdNom, Accepted: true, FrenchName: french}
}

func synonym(cdNom int, french string) *gbif.TaxrefRecord {
	return &gbif.TaxrefRecord{CdNom: cdNom, FrenchName: french}
}

func build(t *testing.T, quota int, include []string, plants ...fakePlant) []species.Reference {
	t.Helper()

	refs, err := speciesref.Build(context.Background(), &fakeSource{plants: plants}, quota, include)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	for _, r := range refs {
		if err := r.Validate(); err != nil {
			t.Errorf("Build() returned an invalid reference: %v", err)
		}
	}
	return refs
}

func names(refs []species.Reference) []string {
	var out []string
	for _, r := range refs {
		out = append(out, r.ScientificName)
	}
	slices.Sort(out)
	return out
}

func expectNames(t *testing.T, refs []species.Reference, want ...string) {
	t.Helper()

	slices.Sort(want)
	if got := names(refs); !slices.Equal(got, want) {
		t.Errorf("species = %q, want %q", got, want)
	}
}

func TestBuild_KeepsTheMostObserved(t *testing.T) {
	refs := build(t, 2, nil,
		fakePlant{key: 1, name: "Hedera helix", count: 30, taxref: accepted(100787, "Lierre grimpant")},
		fakePlant{key: 2, name: "Urtica dioica", count: 20, taxref: accepted(128268, "Ortie dioïque")},
		fakePlant{key: 3, name: "Bellis perennis", count: 10, taxref: accepted(85740, "Pâquerette")},
	)
	expectNames(t, refs, "Hedera helix", "Urtica dioica")
	for _, r := range refs {
		if r.ScientificName == "Hedera helix" &&
			(r.CommonName != "Lierre grimpant" || r.Category != species.CategoryFlora || r.GBIFTaxonKey != 1 || r.INPNCdNom != 100787) {
			t.Errorf("reference = %+v", r)
		}
	}
}

// 1,200 plants for 800 leave room for those that are filtered out.
func TestBuild_AsksForMoreThanTheQuota(t *testing.T) {
	src := &fakeSource{}
	if _, err := speciesref.Build(context.Background(), src, 800, nil); err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if src.limit != 1200 {
		t.Errorf("asked for %d plants, want 1200", src.limit)
	}
}

func TestBuild_MergesSameName(t *testing.T) {
	record := accepted(113525, "Piloselle officinale")
	refs := build(t, 1, nil,
		fakePlant{key: 9, name: "Hedera helix", count: 100, taxref: accepted(100787, "Lierre grimpant")},
		fakePlant{key: 1, name: "Pilosella officinarum", count: 90, taxref: record},
		fakePlant{key: 2, name: "Pilosella officinarum", count: 50, taxref: record},
	)
	// 90 + 50 observations put it before Hedera helix.
	expectNames(t, refs, "Pilosella officinarum")
	if refs[0].GBIFTaxonKey != 1 {
		t.Errorf("gbif key = %d, want the most observed, 1", refs[0].GBIFTaxonKey)
	}
}

func TestBuild_OneSpeciesPerCdNom(t *testing.T) {
	refs := build(t, 5, nil,
		fakePlant{key: 1, name: "Bromus erectus", count: 90, taxref: synonym(86512, "Brome érigé")},
		fakePlant{key: 2, name: "Bromopsis erecta", count: 50, taxref: accepted(86512, "Brome érigé")},
	)
	expectNames(t, refs, "Bromopsis erecta")
}

// Two names of one species count together, or a common plant could miss the cut.
func TestBuild_AddsUpNamesOfOneSpecies(t *testing.T) {
	refs := build(t, 1, nil,
		fakePlant{key: 9, name: "Hedera helix", count: 40, taxref: accepted(100787, "Lierre grimpant")},
		fakePlant{key: 1, name: "Cirsium acaule", count: 30, taxref: synonym(91274, "Cirse sans tige")},
		fakePlant{key: 2, name: "Cirsium acaulon", count: 20, taxref: accepted(91274, "Cirse sans tige")},
	)
	expectNames(t, refs, "Cirsium acaulon")
}

func TestBuild_SkipsWithoutFrenchNameOrTaxref(t *testing.T) {
	refs := build(t, 1, nil,
		fakePlant{key: 1, name: "Pentanema squarrosum", count: 90},
		fakePlant{key: 2, name: "Sine nomine", count: 80, taxref: accepted(1, "")},
		fakePlant{key: 3, name: "Bellis perennis", count: 10, taxref: accepted(85740, "Pâquerette")},
	)
	expectNames(t, refs, "Bellis perennis")
}

func TestBuild_AddsIncluded(t *testing.T) {
	refs := build(t, 1, []string{"Hedera helix", "Taraxacum officinale", "Rara avis"},
		fakePlant{key: 1, name: "Hedera helix", count: 90, taxref: accepted(100787, "Lierre grimpant")},
		fakePlant{key: 2, name: "Urtica dioica", count: 80, taxref: accepted(128268, "Ortie dioïque")},
		fakePlant{key: 3, name: "Taraxacum officinale", unlisted: true, taxref: accepted(125677, "Pissenlit officinal")},
		fakePlant{key: 4, name: "Rara avis", unlisted: true, taxref: accepted(4, "")},
	)
	expectNames(t, refs, "Hedera helix", "Taraxacum officinale", "Rara avis")
	for _, r := range refs {
		if r.ScientificName == "Rara avis" && r.CommonName != "Rara avis" {
			t.Errorf("common name = %q, want the scientific name", r.CommonName)
		}
	}
}

func TestBuild_KeepsIncludedName(t *testing.T) {
	refs := build(t, 5, []string{"Bromus erectus"},
		fakePlant{key: 1, name: "Bromopsis erecta", count: 90, taxref: accepted(86512, "Brome érigé")},
		fakePlant{key: 2, name: "Bromus erectus", unlisted: true, taxref: synonym(86512, "Brome érigé")},
	)
	expectNames(t, refs, "Bromus erectus")
}

func TestBuild_IncludedNotFound(t *testing.T) {
	src := &fakeSource{plants: []fakePlant{{key: 1, name: "Not in taxref", unlisted: true}}}
	for _, name := range []string{"Bellis perenis", "Not in taxref"} {
		_, err := speciesref.Build(context.Background(), src, 5, []string{name})
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("Build() error = %v, want it to name %s", err, name)
		}
	}
}

func TestBuild_IncludedTwiceTheSameSpecies(t *testing.T) {
	src := &fakeSource{plants: []fakePlant{
		{key: 1, name: "Bromopsis erecta", unlisted: true, taxref: accepted(86512, "Brome érigé")},
		{key: 2, name: "Bromus erectus", unlisted: true, taxref: synonym(86512, "Brome érigé")},
	}}
	_, err := speciesref.Build(context.Background(), src, 5, []string{"Bromopsis erecta", "Bromus erectus"})
	if err == nil || !strings.Contains(err.Error(), "Bromus erectus") || !strings.Contains(err.Error(), "Bromopsis erecta") {
		t.Errorf("Build() error = %v, want it to name both plants", err)
	}
}

func TestBuild_SourceError(t *testing.T) {
	down := errors.New("gbif is down")
	src := &fakeSource{err: down, plants: []fakePlant{{key: 1, name: "Hedera helix", count: 1}}}
	if _, err := speciesref.Build(context.Background(), src, 5, nil); !errors.Is(err, down) {
		t.Errorf("Build() error = %v, want %v", err, down)
	}
}
