package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/traily-org/server/internal/domain/species"
)

// importSpeciesQuery adds a species, or updates its imported columns when one
// of them changed. It returns whether the species was added (xmax is 0 for a
// row no transaction has updated), and no row when nothing changed.
const importSpeciesQuery = `
	INSERT INTO species AS s (scientific_name, common_name, category,
		kingdom, phylum, class_name, order_name, family, genus, gbif_taxon_key, inpn_cd_nom)
	VALUES ($1, $2, $3::text::species_category, $4, $5, $6, $7, $8, $9, $10, $11)
	ON CONFLICT (scientific_name) DO UPDATE SET
		common_name = EXCLUDED.common_name,
		category = EXCLUDED.category,
		kingdom = EXCLUDED.kingdom,
		phylum = EXCLUDED.phylum,
		class_name = EXCLUDED.class_name,
		order_name = EXCLUDED.order_name,
		family = EXCLUDED.family,
		genus = EXCLUDED.genus,
		gbif_taxon_key = EXCLUDED.gbif_taxon_key,
		inpn_cd_nom = EXCLUDED.inpn_cd_nom,
		updated_at = now()
	WHERE (s.common_name, s.category, s.kingdom, s.phylum, s.class_name, s.order_name,
			s.family, s.genus, s.gbif_taxon_key, s.inpn_cd_nom)
		IS DISTINCT FROM (EXCLUDED.common_name, EXCLUDED.category, EXCLUDED.kingdom, EXCLUDED.phylum,
			EXCLUDED.class_name, EXCLUDED.order_name, EXCLUDED.family, EXCLUDED.genus,
			EXCLUDED.gbif_taxon_key, EXCLUDED.inpn_cd_nom)
	RETURNING xmax = 0`

// ImportResult counts what an import did to the species it was given.
type ImportResult struct {
	Inserted, Updated, Unchanged int
}

// ImportReference stores refs, all or none of them. A species already there,
// found by its scientific name, only gets the columns of species.Reference:
// its description, protection level, rarity, seasons, area and picture are
// kept. Species missing from refs are kept too.
func (r *SpeciesRepository) ImportReference(ctx context.Context, refs []species.Reference) (ImportResult, error) {
	var result ImportResult
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		for _, ref := range refs {
			var inserted bool
			err := tx.QueryRow(ctx, importSpeciesQuery,
				ref.ScientificName, ref.CommonName, string(ref.Category),
				ref.Taxonomy.Kingdom, ref.Taxonomy.Phylum, ref.Taxonomy.Class,
				ref.Taxonomy.Order, ref.Taxonomy.Family, ref.Taxonomy.Genus,
				ref.GBIFTaxonKey, ref.INPNCdNom,
			).Scan(&inserted)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				result.Unchanged++
			case err != nil:
				return fmt.Errorf("import %s: %w", ref.ScientificName, err)
			case inserted:
				result.Inserted++
			default:
				result.Updated++
			}
		}
		return nil
	})
	if err != nil {
		return ImportResult{}, err
	}
	return result, nil
}
