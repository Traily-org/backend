package speciesref

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/charmbracelet/log"

	"github.com/traily-org/server/internal/domain/species"
	"github.com/traily-org/server/internal/infrastructure/gbif"
)

// Quota is how many of the most observed plants the list holds.
const Quota = 800

// parallelLookups bounds the simultaneous calls to GBIF.
const parallelLookups = 6

// Source is the part of GBIF the list is built from.
type Source interface {
	TopPlants(ctx context.Context, limit int) ([]gbif.Count, error)
	Taxon(ctx context.Context, key int64) (gbif.Taxon, error)
	MatchPlant(ctx context.Context, name string) (gbif.Taxon, error)
	Taxref(ctx context.Context, name string) (gbif.TaxrefRecord, error)
}

// candidate is a plant that may enter the list.
type candidate struct {
	taxon       gbif.Taxon
	taxref      gbif.TaxrefRecord
	occurrences int
	// included plants are kept whatever their rank and names.
	included bool
}

// Build selects the quota plants most observed in France that TAXREF knows
// and names in French, then adds the plants of include that are not among
// them. No two plants share a scientific name or a CD_NOM.
func Build(ctx context.Context, src Source, quota int, include []string) ([]species.Reference, error) {
	// Some plants are filtered out below: ask for more than the quota.
	counts, err := src.TopPlants(ctx, quota*3/2)
	if err != nil {
		return nil, fmt.Errorf("list the most observed plants: %w", err)
	}

	observed, err := lookup(ctx, counts, func(ctx context.Context, c gbif.Count) (*candidate, error) {
		taxon, err := src.Taxon(ctx, c.Key)
		if err != nil {
			return nil, skipNotFound(err)
		}
		taxref, err := src.Taxref(ctx, taxon.ScientificName)
		if err != nil {
			return nil, skipNotFound(err)
		}
		return &candidate{taxon: taxon, taxref: taxref, occurrences: c.Occurrences}, nil
	})
	if err != nil {
		return nil, err
	}
	included, err := lookup(ctx, include, func(ctx context.Context, name string) (*candidate, error) {
		taxon, err := src.MatchPlant(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("plant to include %q: %w", name, err)
		}
		taxref, err := src.Taxref(ctx, taxon.ScientificName)
		if err != nil {
			return nil, fmt.Errorf("plant to include %q: TAXREF: %w", name, err)
		}
		return &candidate{taxon: taxon, taxref: taxref, included: true}, nil
	})
	if err != nil {
		return nil, err
	}

	plants := mergeNames(append(observed, included...))
	plants = slices.DeleteFunc(plants, func(c *candidate) bool {
		return c.taxref.FrenchName == "" && !c.included
	})
	plants, err = mergeCdNoms(plants)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(plants, func(a, b *candidate) int {
		return cmp.Or(cmp.Compare(b.occurrences, a.occurrences), cmp.Compare(a.taxon.ScientificName, b.taxon.ScientificName))
	})
	if len(plants) < quota {
		log.Warn("fewer plants than the quota", "plants", len(plants), "quota", quota)
	}

	var refs []species.Reference
	for i, c := range plants {
		if i < quota || c.included {
			refs = append(refs, c.reference())
		}
	}
	return refs, nil
}

func (c *candidate) reference() species.Reference {
	return species.Reference{
		ScientificName: c.taxon.ScientificName,
		// The IA also shows the scientific name of a plant without French name.
		CommonName:   cmp.Or(c.taxref.FrenchName, c.taxon.ScientificName),
		Category:     species.CategoryFlora,
		Taxonomy:     c.taxon.Taxonomy,
		GBIFTaxonKey: c.taxon.Key,
		INPNCdNom:    c.taxref.CdNom,
	}
}

// mergeNames groups the candidates of same scientific name, which GBIF
// sometimes splits between several keys: the most observed key stands for all.
func mergeNames(candidates []*candidate) []*candidate {
	byName := map[string]*candidate{}
	var merged []*candidate
	for _, c := range candidates {
		name := strings.ToLower(c.taxon.ScientificName)
		first, ok := byName[name]
		if !ok {
			byName[name] = c
			merged = append(merged, c)
			continue
		}
		// Candidates come most observed first, then the included ones.
		first.occurrences += c.occurrences
		first.included = first.included || c.included
	}
	return merged
}

// mergeCdNoms keeps one candidate per TAXREF species: the included one, whose
// name the IA uses, else the accepted name, else the most observed. It counts
// the observations of all. Two included plants cannot be the same species.
func mergeCdNoms(candidates []*candidate) ([]*candidate, error) {
	better := func(a, b *candidate) bool {
		if a.included != b.included {
			return a.included
		}
		if a.taxref.Accepted != b.taxref.Accepted {
			return a.taxref.Accepted
		}
		return a.occurrences > b.occurrences
	}

	position := map[int]int{}
	total := map[int]int{}
	var merged []*candidate
	for _, c := range candidates {
		total[c.taxref.CdNom] += c.occurrences
		i, ok := position[c.taxref.CdNom]
		if !ok {
			position[c.taxref.CdNom] = len(merged)
			merged = append(merged, c)
			continue
		}
		if merged[i].included && c.included {
			return nil, fmt.Errorf("plants to include %q and %q are the same species in TAXREF (CD_NOM %d): keep one",
				merged[i].taxon.ScientificName, c.taxon.ScientificName, c.taxref.CdNom)
		}
		if better(c, merged[i]) {
			merged[i] = c
		}
	}
	for _, c := range merged {
		c.occurrences = total[c.taxref.CdNom]
	}
	return merged, nil
}

func skipNotFound(err error) error {
	if errors.Is(err, gbif.ErrNotFound) {
		return nil
	}
	return err
}

// lookup calls find for each item, a few at a time, and returns what it found
// in the order of items. A nil candidate is left out; the first error stops
// everything.
func lookup[T any](ctx context.Context, items []T, find func(context.Context, T) (*candidate, error)) ([]*candidate, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	found := make([]*candidate, len(items))
	slots := make(chan struct{}, parallelLookups)
	var wg sync.WaitGroup
	for i, item := range items {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			c, err := find(ctx, item)
			if err != nil {
				cancel(err) // only the first cause is kept
				return
			}
			found[i] = c
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	return slices.DeleteFunc(found, func(c *candidate) bool { return c == nil }), nil
}
