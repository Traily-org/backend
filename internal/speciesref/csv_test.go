package speciesref_test

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/traily-org/server/internal/domain/species"
	"github.com/traily-org/server/internal/speciesref"
)

const header = "scientific_name,common_name,category,kingdom,phylum,class,order,family,genus,gbif_taxon_key,inpn_cd_nom\n"

func ptr(s string) *string { return &s }

func oak() species.Reference {
	return species.Reference{
		ScientificName: "Quercus robur",
		CommonName:     "Chêne pédonculé",
		Category:       species.CategoryFlora,
		Taxonomy: species.Taxonomy{
			Kingdom: ptr("Plantae"), Phylum: ptr("Tracheophyta"), Class: ptr("Magnoliopsida"),
			Family: ptr("Fagaceae"), Genus: ptr("Quercus"),
		},
		GBIFTaxonKey: 2878688,
		INPNCdNom:    116759,
	}
}

func daisy() species.Reference {
	return species.Reference{
		ScientificName: "Bellis perennis",
		CommonName:     "Pâquerette",
		Category:       species.CategoryFlora,
		GBIFTaxonKey:   3117424,
		INPNCdNom:      85740,
	}
}

func write(t *testing.T, refs ...species.Reference) string {
	t.Helper()

	var b bytes.Buffer
	if err := speciesref.Write(&b, refs); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	return b.String()
}

func TestWriteRead_RoundTrip(t *testing.T) {
	got, err := speciesref.Read(strings.NewReader(write(t, oak())))
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if want := []species.Reference{oak()}; !reflect.DeepEqual(got, want) {
		t.Errorf("Read(Write()) = %+v, want %+v", got, want)
	}
	if got[0].Taxonomy.Order != nil {
		t.Errorf("order = %q, want nil", *got[0].Taxonomy.Order)
	}
}

func TestWrite_IsSorted(t *testing.T) {
	a, b := write(t, oak(), daisy()), write(t, daisy(), oak())
	if a != b {
		t.Errorf("Write() depends on the input order:\n%s\n%s", a, b)
	}
	if !strings.HasPrefix(a, header+"Bellis perennis,") {
		t.Errorf("Write() = %s, want the header then Bellis perennis", a)
	}
}

func TestRead_RejectsBadFile(t *testing.T) {
	const good = "Bellis perennis,Pâquerette,flora,,,,,,,1,1\n"
	files := map[string]struct{ content, want string }{
		"header":              {"name,category\n", "header"},
		"empty file":          {"", "header"},
		"category":            {header + good + "Quercus robur,Chêne,tree,,,,,,,2,2\n", "line 3"},
		"key not a number":    {header + good + "Quercus robur,Chêne,flora,,,,,,,x,2\n", "line 3"},
		"missing column":      {header + good + "Quercus robur,Chêne,flora\n", "line 3"},
		"duplicate name":      {header + good + "bellis PERENNIS,Chêne,flora,,,,,,,2,2\n", "line 3"},
		"duplicate gbif key":  {header + good + "Quercus robur,Chêne,flora,,,,,,,1,2\n", "line 3"},
		"duplicate inpn code": {header + good + "Quercus robur,Chêne,flora,,,,,,,2,1\n", "line 3"},
	}
	for name, f := range files {
		t.Run(name, func(t *testing.T) {
			_, err := speciesref.Read(strings.NewReader(f.content))
			if err == nil || !strings.Contains(err.Error(), f.want) {
				t.Errorf("Read() error = %v, want it to contain %q", err, f.want)
			}
		})
	}
}
