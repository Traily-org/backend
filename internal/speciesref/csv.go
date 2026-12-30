// Package speciesref builds and holds the species reference list: the plants
// imported into the species table, from GBIF and TAXREF (see SOURCES.md).
package speciesref

import (
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/traily-org/server/internal/domain/species"
)

var columns = []string{
	"scientific_name", "common_name", "category",
	"kingdom", "phylum", "class", "order", "family", "genus",
	"gbif_taxon_key", "inpn_cd_nom",
}

// Read parses and validates a species list. Errors name the faulty line.
func Read(r io.Reader) ([]species.Reference, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = len(columns)

	header, err := reader.Read()
	if err != nil || !slices.Equal(header, columns) {
		return nil, fmt.Errorf("species list: the header must be %s", strings.Join(columns, ","))
	}

	var refs []species.Reference
	seen := map[string]int{}
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return refs, nil
		}
		if err != nil {
			return nil, fmt.Errorf("species list: %w", err)
		}
		line, _ := reader.FieldPos(0)

		ref, err := parse(record)
		if err != nil {
			return nil, fmt.Errorf("species list: line %d: %w", line, err)
		}
		for _, key := range []string{
			"scientific name " + strings.ToLower(ref.ScientificName),
			"GBIF taxon key " + strconv.FormatInt(ref.GBIFTaxonKey, 10),
			"INPN CD_NOM " + strconv.Itoa(ref.INPNCdNom),
		} {
			if first, ok := seen[key]; ok {
				return nil, fmt.Errorf("species list: line %d: %s is already on line %d", line, key, first)
			}
			seen[key] = line
		}
		refs = append(refs, ref)
	}
}

// Write writes refs sorted by category then scientific name, so that two
// versions of the list are easy to compare. It leaves refs untouched.
func Write(w io.Writer, refs []species.Reference) error {
	sorted := slices.Clone(refs)
	slices.SortFunc(sorted, func(a, b species.Reference) int {
		return cmp.Or(cmp.Compare(a.Category, b.Category), cmp.Compare(a.ScientificName, b.ScientificName))
	})

	writer := csv.NewWriter(w)
	if err := writer.Write(columns); err != nil {
		return err
	}
	for _, r := range sorted {
		t := r.Taxonomy
		if err := writer.Write([]string{
			r.ScientificName, r.CommonName, string(r.Category),
			text(t.Kingdom), text(t.Phylum), text(t.Class), text(t.Order), text(t.Family), text(t.Genus),
			strconv.FormatInt(r.GBIFTaxonKey, 10), strconv.Itoa(r.INPNCdNom),
		}); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func parse(record []string) (species.Reference, error) {
	key, err := strconv.ParseInt(record[9], 10, 64)
	if err != nil {
		return species.Reference{}, fmt.Errorf("gbif_taxon_key %q is not a number", record[9])
	}
	cdNom, err := strconv.Atoi(record[10])
	if err != nil {
		return species.Reference{}, fmt.Errorf("inpn_cd_nom %q is not a number", record[10])
	}

	ref := species.Reference{
		ScientificName: record[0],
		CommonName:     record[1],
		Category:       species.Category(record[2]),
		Taxonomy: species.Taxonomy{
			Kingdom: optional(record[3]), Phylum: optional(record[4]), Class: optional(record[5]),
			Order: optional(record[6]), Family: optional(record[7]), Genus: optional(record[8]),
		},
		GBIFTaxonKey: key,
		INPNCdNom:    cdNom,
	}
	return ref, ref.Validate()
}

// optional returns nil for an unknown rank, left empty in the list.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
