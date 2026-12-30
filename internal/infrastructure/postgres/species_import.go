package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/traily-org/server/internal/domain/species"
)

const (
	// renameSpeciesQuery gives the name $1 to the row that already holds this
	// species under another one: another case, or the former name of the same
	// CD_NOM $2 or GBIF key $3. Rows whose name is listed too ($4, lowercase)
	// are other species.
	renameSpeciesQuery = `
		UPDATE species SET scientific_name = $1, updated_at = now()
		WHERE id = (
			SELECT id FROM species
			WHERE lower(scientific_name) = lower($1)
				OR ((inpn_cd_nom = $2 OR gbif_taxon_key = $3) AND lower(scientific_name) <> ALL($4::text[]))
			ORDER BY lower(scientific_name) = lower($1) DESC, inpn_cd_nom IS NOT DISTINCT FROM $2 DESC, id
			LIMIT 1
		) AND NOT EXISTS (SELECT 1 FROM species WHERE scientific_name = $1)`

	// The identifiers are unique: those now given to another name ($1, with
	// the identifiers $2) are taken off the row that held them.
	freeCdNomsQuery = `
		UPDATE species s SET inpn_cd_nom = NULL, updated_at = now()
		FROM unnest($1::text[], $2::integer[]) AS ref(name, cd_nom)
		WHERE s.inpn_cd_nom = ref.cd_nom AND s.scientific_name <> ref.name`
	freeGBIFKeysQuery = `
		UPDATE species s SET gbif_taxon_key = NULL, updated_at = now()
		FROM unnest($1::text[], $2::bigint[]) AS ref(name, gbif_key)
		WHERE s.gbif_taxon_key = ref.gbif_key AND s.scientific_name <> ref.name`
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
// found by its scientific name, else its identifiers, only gets the columns of species.Reference:
// its description, protection level, rarity, seasons, area and picture are
// kept. Species missing from refs are kept too.
func (r *SpeciesRepository) ImportReference(ctx context.Context, refs []species.Reference) (ImportResult, error) {
	var result ImportResult
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		renamed, err := reconcileSpecies(ctx, tx, refs)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			var inserted bool
			err := tx.QueryRow(ctx, importSpeciesQuery,
				ref.ScientificName, ref.CommonName, string(ref.Category),
				ref.Taxonomy.Kingdom, ref.Taxonomy.Phylum, ref.Taxonomy.Class,
				ref.Taxonomy.Order, ref.Taxonomy.Family, ref.Taxonomy.Genus,
				ref.GBIFTaxonKey, ref.INPNCdNom,
			).Scan(&inserted)
			switch {
			case errors.Is(err, pgx.ErrNoRows) && renamed[ref.ScientificName]:
				result.Updated++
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

// reconcileSpecies prepares the stored species for refs: it renames those that
// refs names differently and frees the identifiers that changed owner. It
// returns the new names.
func reconcileSpecies(ctx context.Context, tx pgx.Tx, refs []species.Reference) (map[string]bool, error) {
	names := make([]string, len(refs))
	listed := make([]string, len(refs))
	cdNoms := make([]int, len(refs))
	gbifKeys := make([]int64, len(refs))
	for i, ref := range refs {
		names[i], listed[i] = ref.ScientificName, strings.ToLower(ref.ScientificName)
		cdNoms[i], gbifKeys[i] = ref.INPNCdNom, ref.GBIFTaxonKey
	}

	renamed := map[string]bool{}
	for _, ref := range refs {
		tag, err := tx.Exec(ctx, renameSpeciesQuery, ref.ScientificName, ref.INPNCdNom, ref.GBIFTaxonKey, listed)
		if err != nil {
			return nil, fmt.Errorf("rename to %s: %w", ref.ScientificName, err)
		}
		if tag.RowsAffected() > 0 {
			renamed[ref.ScientificName] = true
		}
	}
	if _, err := tx.Exec(ctx, freeCdNomsQuery, names, cdNoms); err != nil {
		return nil, fmt.Errorf("free the CD_NOMs: %w", err)
	}
	if _, err := tx.Exec(ctx, freeGBIFKeysQuery, names, gbifKeys); err != nil {
		return nil, fmt.Errorf("free the GBIF keys: %w", err)
	}
	return renamed, nil
}
