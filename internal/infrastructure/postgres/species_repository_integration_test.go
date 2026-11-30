//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/species"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/pkg/apperror"
	"github.com/traily-org/server/internal/testutil"
)

// insertSpecies stores a species with the given names and category and
// returns its ID.
func insertSpecies(t *testing.T, pool *pgxpool.Pool, scientific, common, category string) string {
	t.Helper()

	var id string
	err := pool.QueryRow(context.Background(), `
		INSERT INTO species (scientific_name, common_name, category)
		VALUES ($1, $2, $3::species_category)
		RETURNING id::text`, scientific, common, category).Scan(&id)
	if err != nil {
		t.Fatalf("insert species %s: %v", scientific, err)
	}
	return id
}

func TestSpeciesRepository_GetByID_ReturnsTaxonomyAndIdentifiers(t *testing.T) {
	pool := testutil.NewPool(t)
	repo := postgres.NewSpeciesRepository(pool)
	ctx := context.Background()

	var id string
	err := pool.QueryRow(ctx, `
		INSERT INTO species (scientific_name, common_name, category, kingdom, phylum, class_name, order_name, family, genus,
			protection_level, rarity, observation_months, gbif_taxon_key, inpn_cd_nom, ethical_advice)
		VALUES ('Rupicapra rupicapra', 'Chamois', 'fauna', 'Animalia', 'Chordata', 'Mammalia', 'Artiodactyla', 'Bovidae', 'Rupicapra',
			'concern', 'uncommon', '{5,6,7,8,9}', 2441116, 61057, 'Observer de loin, sans approcher.')
		RETURNING id::text`).Scan(&id)
	if err != nil {
		t.Fatalf("insert chamois: %v", err)
	}

	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}

	if got.ScientificName != "Rupicapra rupicapra" || got.Category != species.CategoryFauna {
		t.Fatalf("GetByID() = %+v", got)
	}
	tx := got.Taxonomy
	if tx.Kingdom == nil || *tx.Kingdom != "Animalia" || tx.Class == nil || *tx.Class != "Mammalia" ||
		tx.Order == nil || *tx.Order != "Artiodactyla" || tx.Genus == nil || *tx.Genus != "Rupicapra" {
		t.Fatalf("taxonomy = %+v", tx)
	}
	if got.GBIFTaxonKey == nil || *got.GBIFTaxonKey != 2441116 || got.INPNCdNom == nil || *got.INPNCdNom != 61057 {
		t.Fatalf("identifiers = %v / %v", got.GBIFTaxonKey, got.INPNCdNom)
	}
	if got.ProtectionLevel != species.ProtectionConcern || got.Rarity != species.RarityUncommon {
		t.Fatalf("protection = %q, rarity = %q", got.ProtectionLevel, got.Rarity)
	}
	if len(got.ObservationMonths) != 5 || got.ObservationMonths[0] != 5 || got.ObservationMonths[4] != 9 {
		t.Fatalf("observation months = %v", got.ObservationMonths)
	}
}

func TestSpeciesRepository_GetByID_UnsetFieldsAreEmpty(t *testing.T) {
	pool := testutil.NewPool(t)
	id := insertSpecies(t, pool, "Bellis perennis", "Pâquerette", "flora")

	got, err := postgres.NewSpeciesRepository(pool).GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if got.Taxonomy != (species.Taxonomy{}) || got.GBIFTaxonKey != nil || got.INPNCdNom != nil {
		t.Fatalf("GetByID() = %+v, want unset taxonomy and identifiers", got)
	}
	if got.ObservationMonths == nil || len(got.ObservationMonths) != 0 {
		t.Fatalf("observation months = %v, want an empty non-nil slice", got.ObservationMonths)
	}
	if got.ProtectionLevel != species.ProtectionNone || got.Rarity != species.RarityCommon {
		t.Fatalf("defaults = %q / %q", got.ProtectionLevel, got.Rarity)
	}
}

func TestSpeciesRepository_GetByID_Errors(t *testing.T) {
	repo := postgres.NewSpeciesRepository(testutil.NewPool(t))

	if _, err := repo.GetByID(context.Background(), "00000000-0000-0000-0000-000000000000"); !errors.Is(err, species.ErrNotFound) {
		t.Fatalf("GetByID(missing) error = %v, want %v", err, species.ErrNotFound)
	}
	var appErr *apperror.Error
	if _, err := repo.GetByID(context.Background(), "not-a-uuid"); !errors.As(err, &appErr) || appErr.Code != apperror.CodeValidation {
		t.Fatalf("GetByID(not-a-uuid) error = %v, want a validation error", err)
	}
}

func TestSpeciesRepository_List(t *testing.T) {
	pool := testutil.NewPool(t)
	repo := postgres.NewSpeciesRepository(pool)
	insertSpecies(t, pool, "Gentiana acaulis", "Gentiane acaule", "flora")
	insertSpecies(t, pool, "Leontopodium nivale", "Edelweiss", "flora")
	insertSpecies(t, pool, "Marmota marmota", "Marmotte", "fauna")
	insertSpecies(t, pool, "Parnassius apollo", "Apollon", "insect")
	insertSpecies(t, pool, "Weird_name", "Nom 100% bizarre", "flora")
	flora := species.CategoryFlora

	tests := []struct {
		name      string
		filter    species.Filter
		wantNames []string
		wantTotal int
	}{
		{"all, by common name", species.Filter{Limit: 10}, []string{"Apollon", "Edelweiss", "Gentiane acaule", "Marmotte", "Nom 100% bizarre"}, 5},
		{"by category", species.Filter{Category: &flora, Limit: 10}, []string{"Edelweiss", "Gentiane acaule", "Nom 100% bizarre"}, 3},
		{"query on the common name, any case", species.Filter{Query: "GENTI", Limit: 10}, []string{"Gentiane acaule"}, 1},
		{"query on the scientific name", species.Filter{Query: "marmota", Limit: 10}, []string{"Marmotte"}, 1},
		{"wildcards are literal", species.Filter{Query: "%", Limit: 10}, []string{"Nom 100% bizarre"}, 1},
		{"underscore is literal", species.Filter{Query: "d_n", Limit: 10}, []string{"Nom 100% bizarre"}, 1},
		{"page", species.Filter{Limit: 2, Offset: 1}, []string{"Edelweiss", "Gentiane acaule"}, 5},
		{"no match", species.Filter{Query: "licorne", Limit: 10}, []string{}, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page, err := repo.List(context.Background(), tt.filter)
			if err != nil {
				t.Fatalf("List() error = %v", err)
			}

			names := make([]string, len(page.Items))
			for i, s := range page.Items {
				names[i] = s.CommonName
			}
			if page.Total != tt.wantTotal || len(names) != len(tt.wantNames) {
				t.Fatalf("List() = %v (total %d), want %v (total %d)", names, page.Total, tt.wantNames, tt.wantTotal)
			}
			for i := range names {
				if names[i] != tt.wantNames[i] {
					t.Fatalf("List() = %v, want %v", names, tt.wantNames)
				}
			}
		})
	}
}
