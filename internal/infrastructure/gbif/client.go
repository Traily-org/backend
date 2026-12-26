// Package gbif reads the GBIF API: how often plants are observed in France,
// their classification, and their record in TAXREF, the French taxonomic
// reference of the INPN, which GBIF republishes under CC BY 4.0.
package gbif

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/traily-org/server/internal/domain/species"
)

const (
	// DefaultURL is the public GBIF API.
	DefaultURL = "https://api.gbif.org/v1"

	// vascularPlants is the GBIF taxon key of Tracheophyta: trees, flowers,
	// grasses and ferns, without mosses and algae.
	vascularPlants = "7707728"
	taxrefDataset  = "0e61f8fe-7d25-4f81-ada7-d970bbb2c6d6"

	timeout  = 60 * time.Second
	maxTries = 5
	// maxRetryAfter bounds the wait GBIF may ask for.
	maxRetryAfter = 2 * time.Minute
)

// ErrNotFound is returned when GBIF has no such taxon.
var ErrNotFound = errors.New("taxon not found in GBIF")

// Count is how many times a species was observed.
type Count struct {
	Key         int64
	Occurrences int
}

// Taxon is a species of the GBIF backbone.
type Taxon struct {
	Key int64
	// ScientificName is the canonical name, without authorship.
	ScientificName string
	Taxonomy       species.Taxonomy
}

// TaxrefRecord is what TAXREF says of a scientific name.
type TaxrefRecord struct {
	// CdNom identifies the accepted name of the species.
	CdNom int
	// Accepted reports whether the name looked up is the accepted one, and
	// not a synonym of it.
	Accepted bool
	// FrenchName is empty when TAXREF has none.
	FrenchName string
}

// Client calls the GBIF API.
type Client struct {
	url  string
	http *http.Client
	// backoff is how long to wait after the given failed try, from 1.
	backoff func(try int) time.Duration
}

// New returns a Client of the GBIF API at baseURL.
func New(baseURL string) *Client {
	return &Client{
		url:     baseURL,
		http:    &http.Client{Timeout: timeout},
		backoff: func(try int) time.Duration { return time.Second << try },
	}
}

// TopPlants returns the limit vascular plants most observed in metropolitan
// France since 1990, most observed first. Only records under CC0 or CC BY
// count: the others forbid commercial use.
func (c *Client) TopPlants(ctx context.Context, limit int) ([]Count, error) {
	var body struct {
		Facets []struct {
			Counts []struct {
				Name  string `json:"name"`
				Count int    `json:"count"`
			} `json:"counts"`
		} `json:"facets"`
	}
	err := c.get(ctx, "/occurrence/search", url.Values{
		"taxonKey":           {vascularPlants},
		"country":            {"FR"},
		"hasCoordinate":      {"true"},
		"hasGeospatialIssue": {"false"},
		"occurrenceStatus":   {"PRESENT"},
		"year":               {"1990,*"},
		"license":            {"CC0_1_0", "CC_BY_4_0"},
		// Wild plants only: no fossils and no botanical gardens.
		"basisOfRecord": {
			"HUMAN_OBSERVATION", "OBSERVATION", "PRESERVED_SPECIMEN",
			"MATERIAL_SAMPLE", "MATERIAL_CITATION", "OCCURRENCE",
		},
		"limit":      {"0"},
		"facet":      {"speciesKey"},
		"facetLimit": {strconv.Itoa(limit)},
	}, &body)
	if err != nil {
		return nil, err
	}
	if len(body.Facets) == 0 {
		return nil, errors.New("gbif: no species count in the answer")
	}

	counts := make([]Count, 0, len(body.Facets[0].Counts))
	for _, f := range body.Facets[0].Counts {
		key, err := strconv.ParseInt(f.Name, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("gbif: species key %q is not a number", f.Name)
		}
		counts = append(counts, Count{Key: key, Occurrences: f.Count})
	}
	return counts, nil
}

// usage is a name in GBIF, of the backbone or of a dataset such as TAXREF.
type usage struct {
	Key             int64   `json:"key"`
	TaxonID         string  `json:"taxonID"`
	CanonicalName   string  `json:"canonicalName"`
	Authorship      string  `json:"authorship"`
	Rank            string  `json:"rank"`
	TaxonomicStatus string  `json:"taxonomicStatus"`
	AcceptedKey     int64   `json:"acceptedKey"`
	Kingdom         *string `json:"kingdom"`
	Phylum          *string `json:"phylum"`
	Class           *string `json:"class"`
	Order           *string `json:"order"`
	Family          *string `json:"family"`
	Genus           *string `json:"genus"`
}

func (u usage) taxon(key int64) (Taxon, error) {
	if u.CanonicalName == "" {
		return Taxon{}, fmt.Errorf("gbif: taxon %d has no canonical name", key)
	}
	return Taxon{
		Key:            key,
		ScientificName: u.CanonicalName,
		Taxonomy: species.Taxonomy{
			Kingdom: u.Kingdom, Phylum: u.Phylum, Class: u.Class,
			Order: u.Order, Family: u.Family, Genus: u.Genus,
		},
	}, nil
}

// Taxon returns the species of the backbone identified by key, or
// ErrNotFound.
func (c *Client) Taxon(ctx context.Context, key int64) (Taxon, error) {
	var u usage
	if err := c.get(ctx, speciesPath(key), nil, &u); err != nil {
		return Taxon{}, err
	}
	return u.taxon(key)
}

// MatchPlant returns the plant species of the backbone with exactly this
// scientific name, or ErrNotFound.
func (c *Client) MatchPlant(ctx context.Context, name string) (Taxon, error) {
	var match struct {
		usage
		UsageKey  int64  `json:"usageKey"`
		MatchType string `json:"matchType"`
	}
	if err := c.get(ctx, "/species/match", url.Values{"name": {name}, "kingdom": {"Plantae"}}, &match); err != nil {
		return Taxon{}, err
	}
	if match.MatchType != "EXACT" || match.Rank != "SPECIES" {
		return Taxon{}, ErrNotFound
	}
	return match.taxon(match.UsageKey)
}

// Taxref returns the TAXREF record of a plant species, following synonyms to
// the accepted name, or ErrNotFound.
func (c *Client) Taxref(ctx context.Context, name string) (TaxrefRecord, error) {
	var found struct {
		Results []usage `json:"results"`
	}
	err := c.get(ctx, "/species", url.Values{"datasetKey": {taxrefDataset}, "name": {name}, "limit": {"100"}}, &found)
	if err != nil {
		return TaxrefRecord{}, err
	}

	best, ok := bestUsage(found.Results)
	if !ok {
		return TaxrefRecord{}, ErrNotFound
	}
	record := TaxrefRecord{Accepted: best.TaxonomicStatus == "ACCEPTED"}
	if !record.Accepted {
		var accepted usage
		if err := c.get(ctx, speciesPath(best.AcceptedKey), nil, &accepted); err != nil {
			return TaxrefRecord{}, err
		}
		best = accepted
	}
	if record.CdNom, err = strconv.Atoi(best.TaxonID); err != nil {
		return TaxrefRecord{}, fmt.Errorf("gbif: TAXREF id %q of %s is not a number", best.TaxonID, name)
	}

	var names struct {
		Results []vernacularName `json:"results"`
	}
	if err := c.get(ctx, speciesPath(best.Key)+"/vernacularNames", url.Values{"limit": {"100"}}, &names); err != nil {
		return TaxrefRecord{}, err
	}
	record.FrenchName = frenchName(names.Results)
	return record, nil
}

// bestUsage picks the TAXREF entry of a plant species name: the accepted one,
// else a synonym with an author. A synonym without author is a name once
// given by mistake to another species.
func bestUsage(usages []usage) (usage, bool) {
	var best usage
	bestScore := 0
	for _, u := range usages {
		if u.Rank != "SPECIES" || u.Kingdom == nil || *u.Kingdom != "Plantae" {
			continue
		}
		score := 1
		switch {
		case u.TaxonomicStatus == "ACCEPTED":
			score = 3
		case u.AcceptedKey == 0:
			continue
		case u.Authorship != "":
			score = 2
		}
		if score > bestScore {
			best, bestScore = u, score
		}
	}
	return best, bestScore > 0
}

// vernacularName is what a species is called in one language and territory.
type vernacularName struct {
	Name     string `json:"vernacularName"`
	Language string `json:"language"`
	// Country is an ISO 3166 code: RE is Réunion. It may be empty.
	Country string `json:"country"`
}

// frenchName returns the French name used in metropolitan France, else one
// without territory, else that of an overseas territory. It is empty when
// there is none.
func frenchName(names []vernacularName) string {
	var best string
	bestScore := 0
	for _, n := range names {
		if n.Language != "fra" {
			continue
		}
		score := 1
		switch n.Country {
		case "FR":
			score = 3
		case "":
			score = 2
		}
		if score > bestScore {
			best, bestScore = firstName(n.Name), score
		}
	}
	return best
}

// firstName keeps the most usual of the names TAXREF lists in one field:
// "Sapin blanc, Sapin pectiné".
func firstName(raw string) string {
	name, _, _ := strings.Cut(raw, ",")
	return strings.TrimSpace(name)
}

func speciesPath(key int64) string {
	return "/species/" + strconv.FormatInt(key, 10)
}

// get decodes the JSON answer to a GET into out. It tries again when GBIF is
// overloaded or unreachable, up to maxTries.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	var err error
	for try := 1; try <= maxTries; try++ {
		var retryAfter time.Duration
		var again bool
		if retryAfter, again, err = c.try(ctx, path, query, out); err == nil || !again {
			return err
		}
		if try == maxTries {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(max(c.backoff(try), retryAfter)):
		}
	}
	return fmt.Errorf("gave up after %d tries: %w", maxTries, err)
}

// try calls GBIF once. again reports whether the failure may be temporary.
func (c *Client) try(ctx context.Context, path string, query url.Values, out any) (retryAfter time.Duration, again bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+path+"?"+query.Encode(), nil)
	if err != nil {
		return 0, false, err
	}
	req.Header.Set("User-Agent", "traily-species-import")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, ctx.Err() == nil, fmt.Errorf("call gbif: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() // body fully read or abandoned: nothing to recover

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return 0, false, ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError:
		seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After")) // absent or a date: use the backoff
		return min(time.Duration(seconds)*time.Second, maxRetryAfter), true, fmt.Errorf("gbif: %s returned %s", path, resp.Status)
	case resp.StatusCode != http.StatusOK:
		return 0, false, fmt.Errorf("gbif: %s returned %s", path, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return 0, true, fmt.Errorf("gbif: read the answer of %s: %w", path, err)
	}
	return 0, false, nil
}
