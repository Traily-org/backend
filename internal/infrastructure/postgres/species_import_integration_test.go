//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/species"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/testutil"
)

func ptr(s string) *string { return &s }

func ivy() species.Reference {
	return species.Reference{
		ScientificName: "Hedera helix", CommonName: "Lierre grimpant", Category: species.CategoryFlora,
		Taxonomy: species.Taxonomy{
			Kingdom: ptr("Plantae"), Phylum: ptr("Tracheophyta"), Class: ptr("Magnoliopsida"),
			Order: ptr("Apiales"), Family: ptr("Araliaceae"), Genus: ptr("Hedera"),
		},
		GBIFTaxonKey: 8351737, INPNCdNom: 100787,
	}
}

func daisy() species.Reference {
	return species.Reference{
		ScientificName: "Bellis perennis", CommonName: "Pâquerette vivace", Category: species.CategoryFlora,
		// No class: some ranks are unknown to GBIF.
		Taxonomy:     species.Taxonomy{Kingdom: ptr("Plantae"), Genus: ptr("Bellis")},
		GBIFTaxonKey: 3117424, INPNCdNom: 85740,
	}
}

func importReference(t *testing.T, pool *pgxpool.Pool, want postgres.ImportResult, refs ...species.Reference) {
	t.Helper()

	got, err := postgres.NewSpeciesRepository(pool).ImportReference(context.Background(), refs)
	if err != nil {
		t.Fatalf("ImportReference() error = %v", err)
	}
	if got != want {
		t.Fatalf("ImportReference() = %+v, want %+v", got, want)
	}
}

func getByName(t *testing.T, pool *pgxpool.Pool, name string) species.Species {
	t.Helper()

	var id string
	if err := pool.QueryRow(context.Background(), `SELECT id::text FROM species WHERE scientific_name = $1`, name).Scan(&id); err != nil {
		t.Fatalf("find %s: %v", name, err)
	}
	s, err := postgres.NewSpeciesRepository(pool).GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("GetByID(%s) error = %v", name, err)
	}
	return s
}

func TestImportReference_IsIdempotent(t *testing.T) {
	pool := testutil.NewPool(t)
	importReference(t, pool, postgres.ImportResult{Inserted: 2}, ivy(), daisy())
	first := getByName(t, pool, "Hedera helix")
	if first.CommonName != "Lierre grimpant" || first.Category != species.CategoryFlora ||
		*first.Taxonomy.Class != "Magnoliopsida" || *first.Taxonomy.Order != "Apiales" || *first.Taxonomy.Family != "Araliaceae" ||
		*first.GBIFTaxonKey != 8351737 || *first.INPNCdNom != 100787 {
		t.Fatalf("imported species = %+v", first)
	}

	importReference(t, pool, postgres.ImportResult{Unchanged: 2}, ivy(), daisy())
	if again := getByName(t, pool, "Hedera helix"); again.ID != first.ID || !again.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("second import changed %+v into %+v", first, again)
	}
}

func TestImportReference_UpdatesImportedColumns(t *testing.T) {
	pool := testutil.NewPool(t)
	importReference(t, pool, postgres.ImportResult{Inserted: 2}, ivy(), daisy())
	before := getByName(t, pool, "Bellis perennis")

	changed := daisy()
	changed.CommonName = "Pâquerette"
	changed.Taxonomy.Class = ptr("Magnoliopsida")
	importReference(t, pool, postgres.ImportResult{Updated: 1, Unchanged: 1}, ivy(), changed)

	after := getByName(t, pool, "Bellis perennis")
	if after.ID != before.ID || after.CommonName != "Pâquerette" || after.Taxonomy.Class == nil || !after.UpdatedAt.After(before.UpdatedAt) {
		t.Fatalf("updated species = %+v, was %+v", after, before)
	}
}

func TestImportReference_KeepsEnrichment(t *testing.T) {
	pool := testutil.NewPool(t)
	// Entered by hand before the import, with the columns it does not own.
	_, err := pool.Exec(context.Background(), `
		INSERT INTO species (scientific_name, common_name, category, description, ethical_advice, protection_level,
			rarity, observation_months, image_url, distribution)
		VALUES ('Hedera helix', 'Lierre', 'flora', 'Une liane.', 'Ne pas cueillir.', 'strictly_protected',
			'rare', '{9,10}', 'https://example.org/ivy.jpg',
			ST_GeomFromText('MULTIPOLYGON(((0 0, 1 0, 1 1, 0 0)))', 4326))`)
	if err != nil {
		t.Fatalf("insert ivy: %v", err)
	}

	importReference(t, pool, postgres.ImportResult{Updated: 1}, ivy())

	got := getByName(t, pool, "Hedera helix")
	if got.CommonName != "Lierre grimpant" || got.GBIFTaxonKey == nil {
		t.Errorf("imported columns = %+v", got)
	}
	if got.Description == nil || *got.Description != "Une liane." || got.EthicalAdvice == nil || *got.EthicalAdvice != "Ne pas cueillir." ||
		got.ProtectionLevel != species.ProtectionStrictlyProtected || got.Rarity != species.RarityRare ||
		len(got.ObservationMonths) != 2 || got.ImageURL == nil {
		t.Errorf("the import changed columns it does not own: %+v", got)
	}
	var located bool
	if err := pool.QueryRow(context.Background(), `SELECT distribution IS NOT NULL FROM species`).Scan(&located); err != nil || !located {
		t.Errorf("distribution kept = %v, %v", located, err)
	}
}

func TestImportReference_KeepsUnlistedSpecies(t *testing.T) {
	pool := testutil.NewPool(t)
	importReference(t, pool, postgres.ImportResult{Inserted: 2}, ivy(), daisy())
	importReference(t, pool, postgres.ImportResult{Unchanged: 1}, ivy())
	getByName(t, pool, "Bellis perennis")
}

func TestImportReference_RollsBack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool := testutil.NewPool(t)
	duplicate := daisy()
	duplicate.INPNCdNom = ivy().INPNCdNom

	_, err := postgres.NewSpeciesRepository(pool).ImportReference(ctx, []species.Reference{ivy(), duplicate})
	if err == nil || !strings.Contains(err.Error(), "Bellis perennis") {
		t.Fatalf("ImportReference() error = %v, want it to name Bellis perennis", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM species`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("species after a failed import = %d, %v, want 0", count, err)
	}
}
