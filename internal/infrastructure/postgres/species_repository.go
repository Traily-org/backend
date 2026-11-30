package postgres

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/species"
)

const (
	speciesColumns = `id::text, scientific_name, common_name, category::text,
		kingdom, phylum, class_name, order_name, family, genus,
		description, ethical_advice, protection_level::text, rarity::text,
		observation_months, image_url, gbif_taxon_key, inpn_cd_nom, created_at, updated_at`

	getSpeciesQuery = `SELECT ` + speciesColumns + ` FROM species WHERE id = $1`

	// speciesFilter matches the category $1 and the name pattern $2, both
	// optional. The pattern is escaped by likePattern.
	speciesFilter = `
		($1::text IS NULL OR category = $1::text::species_category)
		AND ($2::text IS NULL
			OR lower(common_name) LIKE $2 ESCAPE '\'
			OR lower(scientific_name) LIKE $2 ESCAPE '\')`

	listSpeciesQuery = `
		SELECT ` + speciesColumns + `
		FROM species
		WHERE ` + speciesFilter + `
		ORDER BY lower(common_name), id
		LIMIT $3 OFFSET $4`

	countSpeciesQuery = `SELECT count(*) FROM species WHERE ` + speciesFilter
)

// SpeciesRepository is the PostgreSQL implementation of species.Repository.
type SpeciesRepository struct {
	pool *pgxpool.Pool
}

// NewSpeciesRepository returns a SpeciesRepository backed by the given pool.
func NewSpeciesRepository(pool *pgxpool.Pool) *SpeciesRepository {
	return &SpeciesRepository{pool: pool}
}

// GetByID returns the species identified by id, or species.ErrNotFound.
func (r *SpeciesRepository) GetByID(ctx context.Context, id string) (species.Species, error) {
	s, err := scanSpecies(r.pool.QueryRow(ctx, getSpeciesQuery, id))
	if err != nil {
		return species.Species{}, mapError(err, species.ErrNotFound)
	}
	return s, nil
}

// List returns the species matching f, sorted by common name, with the total
// number of matches.
func (r *SpeciesRepository) List(ctx context.Context, f species.Filter) (species.Page, error) {
	var category, pattern *string
	if f.Category != nil {
		c := string(*f.Category)
		category = &c
	}
	if f.Query != "" {
		p := likePattern(f.Query)
		pattern = &p
	}

	var total int
	if err := r.pool.QueryRow(ctx, countSpeciesQuery, category, pattern).Scan(&total); err != nil {
		return species.Page{}, mapError(err, species.ErrNotFound)
	}

	rows, err := r.pool.Query(ctx, listSpeciesQuery, category, pattern, f.Limit, f.Offset)
	if err != nil {
		return species.Page{}, mapError(err, species.ErrNotFound)
	}
	defer rows.Close()

	items := []species.Species{}
	for rows.Next() {
		s, err := scanSpecies(rows)
		if err != nil {
			return species.Page{}, mapError(err, species.ErrNotFound)
		}
		items = append(items, s)
	}
	if err := rows.Err(); err != nil {
		return species.Page{}, mapError(err, species.ErrNotFound)
	}

	return species.Page{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset}, nil
}

// likePattern turns a search query into a lowercase LIKE pattern matching
// names that contain it, escaping the LIKE wildcards it may contain.
func likePattern(query string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(query))
	return "%" + escaped + "%"
}

func scanSpecies(row pgx.Row) (species.Species, error) {
	var (
		s                         species.Species
		category, protection, rar string
		months                    []int16
	)
	err := row.Scan(
		&s.ID, &s.ScientificName, &s.CommonName, &category,
		&s.Taxonomy.Kingdom, &s.Taxonomy.Phylum, &s.Taxonomy.Class, &s.Taxonomy.Order, &s.Taxonomy.Family, &s.Taxonomy.Genus,
		&s.Description, &s.EthicalAdvice, &protection, &rar,
		&months, &s.ImageURL, &s.GBIFTaxonKey, &s.INPNCdNom, &s.CreatedAt, &s.UpdatedAt,
	)
	if err != nil {
		return species.Species{}, err
	}

	s.Category = species.Category(category)
	s.ProtectionLevel = species.ProtectionLevel(protection)
	s.Rarity = species.Rarity(rar)
	s.ObservationMonths = make([]int, len(months))
	for i, m := range months {
		s.ObservationMonths[i] = int(m)
	}
	return s, nil
}
