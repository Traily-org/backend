package migrations

import (
	"strings"
	"testing"
)

func TestScripts_ReversibleFromFirstReversible(t *testing.T) {
	entries, err := files.ReadDir(".")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = true
	}

	for name := range names {
		if IsDown(name) {
			up := strings.TrimSuffix(name, downSuffix) + ".sql"
			if !names[up] {
				t.Errorf("%s has no migration %s", name, up)
			}
			continue
		}
		if name >= FirstReversible && !names[DownName(name)] {
			t.Errorf("%s has no down script %s: migrations from %s on must be reversible", name, DownName(name), FirstReversible)
		}
	}
}

func TestDownName(t *testing.T) {
	if got := DownName("032_species_taxonomy.sql"); got != "032_species_taxonomy.down.sql" {
		t.Errorf("DownName() = %q", got)
	}
	if !IsDown("032_species_taxonomy.down.sql") || IsDown("032_species_taxonomy.sql") {
		t.Error("IsDown() does not tell down scripts apart")
	}
}
