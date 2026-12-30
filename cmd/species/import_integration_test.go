//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/speciesref"
	"github.com/traily-org/server/internal/testutil"
)

func TestImportSpecies_WholeListTwice(t *testing.T) {
	refs, err := speciesref.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	pool := testutil.NewPool(t)

	for _, want := range []postgres.ImportResult{{Inserted: len(refs)}, {Unchanged: len(refs)}} {
		got, err := importSpecies(context.Background(), pool)
		if err != nil {
			t.Fatalf("importSpecies() error = %v", err)
		}
		if got != want {
			t.Errorf("importSpecies() = %+v, want %+v", got, want)
		}
	}
}
