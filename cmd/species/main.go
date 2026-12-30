// Command species maintains the species reference: "fetch" rebuilds the list
// of plants from GBIF and TAXREF, "import" stores the list shipped with the
// binary in the database. Importing is safe to repeat, production included.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/charmbracelet/log"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/config"
	"github.com/traily-org/server/internal/infrastructure/gbif"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/speciesref"
	"github.com/traily-org/server/migrations"
)

const usage = "usage: species import | species fetch [-out file]"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if len(os.Args) < 2 {
		log.Fatal(usage)
	}
	switch os.Args[1] {
	case "fetch":
		flags := flag.NewFlagSet("fetch", flag.ExitOnError)
		out := flags.String("out", "internal/speciesref/species.csv", "file to write the list to")
		_ = flags.Parse(os.Args[2:]) // ExitOnError: never returns an error
		if err := fetch(ctx, gbif.New(gbif.DefaultURL), speciesref.Included(), *out); err != nil {
			log.Fatalf("failed to fetch the species list: %v", err)
		}
	case "import":
		pool, err := postgres.Connect(ctx, config.Load().DB.DSN())
		if err != nil {
			log.Fatalf("failed to connect to database: %v", err)
		}
		defer pool.Close()

		result, err := importSpecies(ctx, pool)
		if err != nil {
			log.Fatalf("failed to import the species: %v", err)
		}
		log.Info("species imported", "added", result.Inserted, "updated", result.Updated, "unchanged", result.Unchanged)
	default:
		log.Fatal(usage)
	}
}

// importSpecies stores the list shipped with the binary, after the pending
// migrations.
func importSpecies(ctx context.Context, pool *pgxpool.Pool) (postgres.ImportResult, error) {
	refs, err := speciesref.Embedded()
	if err != nil {
		return postgres.ImportResult{}, err
	}
	if err := migrations.Run(ctx, pool); err != nil {
		return postgres.ImportResult{}, fmt.Errorf("run migrations: %w", err)
	}
	return postgres.NewSpeciesRepository(pool).ImportReference(ctx, refs)
}

// fetch builds the species list from src and writes it to path. The list is
// replaced at once: a failure leaves the previous one as it was.
func fetch(ctx context.Context, src speciesref.Source, include []string, path string) error {
	refs, err := speciesref.Build(ctx, src, speciesref.Quota, include)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // already renamed on success
	if err := speciesref.Write(tmp, refs); err != nil {
		_ = tmp.Close() // the write error matters more
		return fmt.Errorf("write %s: %w", tmp.Name(), err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	log.Info("species list written", "species", len(refs), "file", path)
	return nil
}
