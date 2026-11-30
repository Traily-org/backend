// Package species holds the species reference: the plants, animals and
// insects hikers can observe, with their taxonomy, protection status and the
// identifiers of the databases they are imported from.
package species

import "time"

// Pagination bounds of List.
const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// Category is the broad group of a species. It mirrors the species_category
// database enum.
type Category string

// Supported categories.
const (
	CategoryFlora  Category = "flora"
	CategoryFauna  Category = "fauna"
	CategoryInsect Category = "insect"
)

// Valid reports whether c is a supported category.
func (c Category) Valid() bool {
	switch c {
	case CategoryFlora, CategoryFauna, CategoryInsect:
		return true
	default:
		return false
	}
}

// ProtectionLevel is the legal protection status of a species. It mirrors the
// protection_level database enum.
type ProtectionLevel string

// Supported protection levels, from least to most protected.
const (
	ProtectionNone              ProtectionLevel = "none"
	ProtectionConcern           ProtectionLevel = "concern"
	ProtectionVulnerable        ProtectionLevel = "vulnerable"
	ProtectionEndangered        ProtectionLevel = "endangered"
	ProtectionStrictlyProtected ProtectionLevel = "strictly_protected"
)

// Rarity is how rarely a species is observed. It mirrors the rarity_level
// database enum.
type Rarity string

// Supported rarities, from most to least frequent.
const (
	RarityCommon    Rarity = "common"
	RarityUncommon  Rarity = "uncommon"
	RarityRare      Rarity = "rare"
	RarityLegendary Rarity = "legendary"
)

// Taxonomy is the classification of a species, from kingdom to genus. Every
// rank is optional: the reference databases do not always provide them all.
type Taxonomy struct {
	Kingdom *string
	Phylum  *string
	Class   *string
	Order   *string
	Family  *string
	Genus   *string
}

// Species is a species of the reference.
type Species struct {
	ID             string
	ScientificName string
	CommonName     string
	Category       Category
	Taxonomy       Taxonomy
	Description    *string
	// EthicalAdvice tells hikers how to observe the species without harming
	// it.
	EthicalAdvice   *string
	ProtectionLevel ProtectionLevel
	Rarity          Rarity
	// ObservationMonths lists the months (1 to 12) the species can be
	// observed in. Empty means unknown.
	ObservationMonths []int
	ImageURL          *string
	// GBIFTaxonKey is the taxon key of the species in GBIF.
	GBIFTaxonKey *int64
	// INPNCdNom is the CD_NOM of the species in TAXREF (INPN).
	INPNCdNom *int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Filter selects the species returned by List. Zero values match all.
type Filter struct {
	Category *Category
	// Query matches species whose common or scientific name contains it,
	// ignoring case.
	Query string
	// Limit defaults to DefaultLimit and is capped at MaxLimit.
	Limit  int
	Offset int
}

// Page is a page of species, sorted by common name, with the total number of
// species matching the filter.
type Page struct {
	Items  []Species
	Total  int
	Limit  int
	Offset int
}
