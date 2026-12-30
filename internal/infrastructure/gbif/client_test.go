package gbif

import (
	"context"
	"errors"
	"fmt"
	nethttp "net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// newTestClient returns a client of a fake GBIF that does not wait between
// two tries.
func newTestClient(t *testing.T, handler nethttp.HandlerFunc) *Client {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c := New(server.URL)
	c.backoff = func(int) time.Duration { return 0 }
	return c
}

// routes answers each path with a JSON body, and 404 to any other.
func routes(bodies map[string]string) nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, r *nethttp.Request) {
		body, ok := bodies[r.URL.Path]
		if !ok {
			nethttp.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, body)
	}
}

func TestTopPlants_SendsFilters(t *testing.T) {
	c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
		want := map[string][]string{
			"taxonKey":           {"7707728"},
			"country":            {"FR"},
			"hasCoordinate":      {"true"},
			"hasGeospatialIssue": {"false"},
			"occurrenceStatus":   {"PRESENT"},
			"year":               {"1990,*"},
			"license":            {"CC0_1_0", "CC_BY_4_0"},
			"limit":              {"0"},
			"facet":              {"speciesKey"},
			"facetLimit":         {"2"},
			"basisOfRecord": {
				"HUMAN_OBSERVATION", "OBSERVATION", "PRESERVED_SPECIMEN",
				"MATERIAL_SAMPLE", "MATERIAL_CITATION", "OCCURRENCE",
			},
		}
		if r.URL.Path != "/occurrence/search" {
			t.Errorf("path = %s", r.URL.Path)
		}
		got := r.URL.Query()
		if len(got) != len(want) {
			t.Errorf("query = %v, want %v", got, want)
		}
		for name, values := range want {
			if !slices.Equal(got[name], values) {
				t.Errorf("%s = %v, want %v", name, got[name], values)
			}
		}
		if ua := r.UserAgent(); ua != "traily-species-import" {
			t.Errorf("user agent = %q", ua)
		}
		_, _ = fmt.Fprint(w, `{"facets":[{"field":"SPECIES_KEY","counts":[{"name":"8351737","count":451836},{"name":"2878688","count":300}]}]}`)
	})

	got, err := c.TopPlants(context.Background(), 2)
	if err != nil {
		t.Fatalf("TopPlants() error = %v", err)
	}
	if want := []Count{{8351737, 451836}, {2878688, 300}}; !slices.Equal(got, want) {
		t.Errorf("TopPlants() = %v, want %v", got, want)
	}
}

func TestTopPlants_WithoutFacetIsAnError(t *testing.T) {
	c := newTestClient(t, routes(map[string]string{"/occurrence/search": `{"facets":[]}`}))
	if got, err := c.TopPlants(context.Background(), 2); err == nil {
		t.Errorf("TopPlants() = %v, want an error", got)
	}
}

func TestTaxon(t *testing.T) {
	c := newTestClient(t, routes(map[string]string{
		"/species/2878688": `{"key":2878688,"scientificName":"Quercus robur L.","canonicalName":"Quercus robur",
			"kingdom":"Plantae","phylum":"Tracheophyta","class":"Magnoliopsida","family":"Fagaceae","genus":"Quercus"}`,
	}))

	got, err := c.Taxon(context.Background(), 2878688)
	if err != nil {
		t.Fatalf("Taxon() error = %v", err)
	}
	if got.Key != 2878688 || got.ScientificName != "Quercus robur" {
		t.Errorf("Taxon() = %+v", got)
	}
	if got.Taxonomy.Class == nil || *got.Taxonomy.Class != "Magnoliopsida" || got.Taxonomy.Order != nil {
		t.Errorf("taxonomy = %+v, want the class and no order", got.Taxonomy)
	}

	if _, err := c.Taxon(context.Background(), 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("Taxon() of an unknown key: error = %v, want ErrNotFound", err)
	}
}

func TestMatchPlant(t *testing.T) {
	tests := map[string]struct {
		body    string
		wantErr bool
	}{
		"exact species": {`{"usageKey":3117424,"canonicalName":"Bellis perennis","rank":"SPECIES","matchType":"EXACT","kingdom":"Plantae"}`, false},
		"fuzzy":         {`{"usageKey":3117424,"canonicalName":"Bellis perennis","rank":"SPECIES","matchType":"FUZZY"}`, true},
		"genus only":    {`{"usageKey":1,"canonicalName":"Bellis","rank":"GENUS","matchType":"EXACT"}`, true},
		"no match":      {`{"matchType":"NONE"}`, true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
				if q := r.URL.Query(); r.URL.Path != "/species/match" || q.Get("name") != "Bellis perennis" || q.Get("kingdom") != "Plantae" {
					t.Errorf("request = %s", r.URL)
				}
				_, _ = fmt.Fprint(w, tt.body)
			})
			got, err := c.MatchPlant(context.Background(), "Bellis perennis")
			if tt.wantErr {
				if !errors.Is(err, ErrNotFound) {
					t.Errorf("MatchPlant() = %+v, %v, want ErrNotFound", got, err)
				}
				return
			}
			if err != nil || got.Key != 3117424 || got.ScientificName != "Bellis perennis" {
				t.Errorf("MatchPlant() = %+v, %v", got, err)
			}
		})
	}
}

func TestTaxref_AcceptedName(t *testing.T) {
	c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
		switch r.URL.Path {
		case "/species":
			if q := r.URL.Query(); q.Get("datasetKey") != "0e61f8fe-7d25-4f81-ada7-d970bbb2c6d6" || q.Get("name") != "Hedera helix" {
				t.Errorf("query = %v", q)
			}
			_, _ = fmt.Fprint(w, `{"results":[
				{"key":2,"taxonID":"718853","rank":"CULTIVAR","taxonomicStatus":"SYNONYM","kingdom":"Plantae","acceptedKey":1},
				{"key":1,"taxonID":"100787","rank":"SPECIES","taxonomicStatus":"ACCEPTED","kingdom":"Plantae"}]}`)
		case "/species/1/vernacularNames":
			_, _ = fmt.Fprint(w, `{"results":[
				{"vernacularName":"Ivy","language":"eng"},
				{"vernacularName":"Lierre grimpant, Herbe de saint Jean","language":"fra"},
				{"vernacularName":"Lierre","language":"fra"}]}`)
		default:
			nethttp.NotFound(w, r)
		}
	})

	got, err := c.Taxref(context.Background(), "Hedera helix")
	if err != nil {
		t.Fatalf("Taxref() error = %v", err)
	}
	if want := (TaxrefRecord{CdNom: 100787, Accepted: true, FrenchName: "Lierre grimpant"}); got != want {
		t.Errorf("Taxref() = %+v, want %+v", got, want)
	}
}

func TestTaxref_FollowsSynonym(t *testing.T) {
	c := newTestClient(t, routes(map[string]string{
		"/species":                   `{"results":[{"key":5,"taxonID":"86601","rank":"SPECIES","taxonomicStatus":"SYNONYM","kingdom":"Plantae","authorship":"Huds., 1762","acceptedKey":6}]}`,
		"/species/6":                 `{"key":6,"taxonID":"86512","canonicalName":"Bromopsis erecta"}`,
		"/species/6/vernacularNames": `{"results":[{"vernacularName":"Brome érigé, Brome dressé","language":"fra"}]}`,
	}))

	got, err := c.Taxref(context.Background(), "Bromus erectus")
	if err != nil {
		t.Fatalf("Taxref() error = %v", err)
	}
	if want := (TaxrefRecord{CdNom: 86512, FrenchName: "Brome érigé"}); got != want {
		t.Errorf("Taxref() = %+v, want %+v", got, want)
	}
}

// TAXREF also lists names once misapplied to another plant, without author:
// Calystegia sepium is not Ipomoea fimbriosepala.
func TestTaxref_IgnoresMisappliedName(t *testing.T) {
	c := newTestClient(t, routes(map[string]string{
		"/species": `{"results":[
			{"key":1,"taxonID":"924665","rank":"SPECIES","taxonomicStatus":"SYNONYM","kingdom":"Plantae","authorship":"","acceptedKey":10},
			{"key":2,"taxonID":"87560","rank":"SPECIES","taxonomicStatus":"SYNONYM","kingdom":"Plantae","authorship":"(L.) R.Br., 1810","acceptedKey":20}]}`,
		"/species/20":                 `{"key":20,"taxonID":"92353"}`,
		"/species/20/vernacularNames": `{"results":[{"vernacularName":"Liseron des haies","language":"fra"}]}`,
	}))

	got, err := c.Taxref(context.Background(), "Calystegia sepium")
	if err != nil || got.CdNom != 92353 || got.FrenchName != "Liseron des haies" {
		t.Errorf("Taxref() = %+v, %v, want Liseron des haies", got, err)
	}
}

func TestTaxref_IgnoresOtherKingdom(t *testing.T) {
	c := newTestClient(t, routes(map[string]string{
		"/species": `{"results":[{"key":1,"taxonID":"12","rank":"SPECIES","taxonomicStatus":"ACCEPTED","kingdom":"Animalia"}]}`,
	}))
	if got, err := c.Taxref(context.Background(), "Oenanthe oenanthe"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Taxref() = %+v, %v, want ErrNotFound", got, err)
	}
}

func TestTaxref_WithoutFrenchName(t *testing.T) {
	c := newTestClient(t, routes(map[string]string{
		"/species":                   `{"results":[{"key":1,"taxonID":"12","rank":"SPECIES","taxonomicStatus":"ACCEPTED","kingdom":"Plantae"}]}`,
		"/species/1/vernacularNames": `{"results":[{"vernacularName":"Ivy","language":"eng"}]}`,
	}))
	got, err := c.Taxref(context.Background(), "Hedera helix")
	if err != nil || got.CdNom != 12 || got.FrenchName != "" {
		t.Errorf("Taxref() = %+v, %v, want no French name", got, err)
	}
}

// TAXREF gives one name per territory: Réunion's and New Caledonia's differ.
func TestTaxref_PrefersMetropolitanName(t *testing.T) {
	const (
		unknown = `{"vernacularName":"Amande glaciale","language":"fra"}`
		reunion = `{"vernacularName":"Absinthe","language":"fra","country":"RE"}`
		france  = `{"vernacularName":"Tanaisie commune, Sent-bon","language":"fra","country":"FR"}`
	)
	for names, want := range map[string]string{
		unknown + "," + reunion + "," + france: "Tanaisie commune",
		france + "," + unknown:                 "Tanaisie commune",
		reunion + "," + unknown:                "Amande glaciale",
		reunion:                                "Absinthe",
	} {
		c := newTestClient(t, routes(map[string]string{
			"/species":                   `{"results":[{"key":1,"taxonID":"125474","rank":"SPECIES","taxonomicStatus":"ACCEPTED","kingdom":"Plantae"}]}`,
			"/species/1/vernacularNames": `{"results":[` + names + `]}`,
		}))
		got, err := c.Taxref(context.Background(), "Tanacetum vulgare")
		if err != nil || got.FrenchName != want {
			t.Errorf("Taxref() with %s = %+v, %v, want %s", names, got, err, want)
		}
	}
}

func TestFrenchName_KeepsFirst(t *testing.T) {
	for raw, want := range map[string]string{
		"Dactyle aggloméré, Dactyle vulgaire": "Dactyle aggloméré",
		"Céraiste commun , Mouron d'alouette": "Céraiste commun",
		"Ortie dioïque":                       "Ortie dioïque",
	} {
		if got := firstName(raw); got != want {
			t.Errorf("firstName(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestClient_RetriesThenSucceeds(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if calls++; calls == 1 {
			w.WriteHeader(nethttp.StatusTooManyRequests)
			return
		}
		_, _ = fmt.Fprint(w, `{"key":1,"canonicalName":"Hedera helix"}`)
	})
	if _, err := c.Taxon(context.Background(), 1); err != nil || calls != 2 {
		t.Errorf("Taxon() error = %v after %d calls, want nil after 2", err, calls)
	}
}

func TestClient_GivesUp(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w nethttp.ResponseWriter, r *nethttp.Request) {
		calls++
		w.WriteHeader(nethttp.StatusServiceUnavailable)
	})
	if _, err := c.Taxon(context.Background(), 1); err == nil || calls != 5 {
		t.Errorf("Taxon() error = %v after %d calls, want an error after 5", err, calls)
	}
}
