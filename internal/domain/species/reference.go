package species

import (
	"errors"
	"fmt"
	"strings"
)

// Reference is a species as the reference databases describe it: the columns
// the import owns. Descriptions, protection status, seasons and pictures are
// filled in separately.
type Reference struct {
	// ScientificName is the GBIF canonical name, without authorship: the name
	// the species identification answers with.
	ScientificName string
	CommonName     string
	Category       Category
	Taxonomy       Taxonomy
	GBIFTaxonKey   int64
	INPNCdNom      int
}

// Validate reports the first problem that prevents r from being imported.
func (r Reference) Validate() error {
	switch {
	case strings.TrimSpace(r.ScientificName) == "":
		return errors.New("scientific name is empty")
	case strings.TrimSpace(r.CommonName) == "":
		return fmt.Errorf("%s: common name is empty", r.ScientificName)
	case !r.Category.Valid():
		return fmt.Errorf("%s: unknown category %q", r.ScientificName, r.Category)
	case r.GBIFTaxonKey <= 0:
		return fmt.Errorf("%s: invalid GBIF taxon key %d", r.ScientificName, r.GBIFTaxonKey)
	case r.INPNCdNom <= 0:
		return fmt.Errorf("%s: invalid INPN CD_NOM %d", r.ScientificName, r.INPNCdNom)
	}
	return nil
}
