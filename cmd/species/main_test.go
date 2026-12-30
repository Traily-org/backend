package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/traily-org/server/internal/infrastructure/gbif"
)

// stubSource is a GBIF that knows a single plant, or fails with err.
type stubSource struct{ err error }

func (s stubSource) TopPlants(context.Context, int) ([]gbif.Count, error) {
	return []gbif.Count{{Key: 1, Occurrences: 10}}, s.err
}

func (s stubSource) Taxon(context.Context, int64) (gbif.Taxon, error) {
	return gbif.Taxon{Key: 1, ScientificName: "Hedera helix"}, nil
}

func (s stubSource) MatchPlant(ctx context.Context, _ string) (gbif.Taxon, error) {
	return s.Taxon(ctx, 1)
}

func (s stubSource) Taxref(context.Context, string) (gbif.TaxrefRecord, error) {
	return gbif.TaxrefRecord{CdNom: 100787, Accepted: true, FrenchName: "Lierre grimpant"}, nil
}

func oldList(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "species.csv")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func read(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestFetch_ReplacesTheList(t *testing.T) {
	path := oldList(t)
	if err := fetch(context.Background(), stubSource{}, []string{"Hedera helix"}, path); err != nil {
		t.Fatalf("fetch() error = %v", err)
	}
	if got := read(t, path); !strings.Contains(got, "Hedera helix,Lierre grimpant,flora") {
		t.Errorf("list = %q", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644", info.Mode())
	}
}

func TestFetch_KeepsOldFileOnError(t *testing.T) {
	path := oldList(t)
	down := errors.New("gbif is down")
	if err := fetch(context.Background(), stubSource{err: down}, nil, path); !errors.Is(err, down) {
		t.Fatalf("fetch() error = %v, want %v", err, down)
	}
	if got := read(t, path); got != "old" {
		t.Errorf("list = %q, want it untouched", got)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Errorf("directory = %v, %v, want no leftover file", entries, err)
	}
}
