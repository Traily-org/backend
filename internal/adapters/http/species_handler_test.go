package http

import (
	"context"
	"encoding/json"
	nethttp "net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/traily-org/server/internal/adapters/http/response"
	"github.com/traily-org/server/internal/domain/species"
)

type fakeSpeciesService struct {
	getFn  func(ctx context.Context, id string) (species.Species, error)
	listFn func(ctx context.Context, f species.Filter) (species.Page, error)
}

func (f *fakeSpeciesService) Get(ctx context.Context, id string) (species.Species, error) {
	return f.getFn(ctx, id)
}

func (f *fakeSpeciesService) List(ctx context.Context, flt species.Filter) (species.Page, error) {
	return f.listFn(ctx, flt)
}

func serveSpecies(t *testing.T, svc *fakeSpeciesService, path, userID string) (*httptest.ResponseRecorder, envelope) {
	t.Helper()

	srv, err := NewServer(Deps{
		Users:        NewUserHandler(&fakeUserService{}),
		Auth:         noopAuthRoutes{},
		Species:      NewSpeciesHandler(svc),
		Authenticate: testAuthenticate,
	})
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}
	req := httptest.NewRequest(nethttp.MethodGet, path, nil)
	if userID != "" {
		req.Header.Set(testUserHeader, userID)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	var env envelope
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("invalid JSON body %q: %v", rec.Body.String(), err)
		}
	}
	return rec, env
}

func chamois() species.Species {
	animalia, mammalia, genus := "Animalia", "Mammalia", "Rupicapra"
	key, cdNom := int64(2441116), 61057
	return species.Species{
		ID:                "s-1",
		ScientificName:    "Rupicapra rupicapra",
		CommonName:        "Chamois",
		Category:          species.CategoryFauna,
		Taxonomy:          species.Taxonomy{Kingdom: &animalia, Class: &mammalia, Genus: &genus},
		ProtectionLevel:   species.ProtectionConcern,
		Rarity:            species.RarityUncommon,
		ObservationMonths: []int{5, 6, 7},
		GBIFTaxonKey:      &key,
		INPNCdNom:         &cdNom,
		CreatedAt:         createdAt,
		UpdatedAt:         createdAt,
	}
}

func TestSpeciesHandler_List_PassesTheFilterAndReturnsAPage(t *testing.T) {
	svc := &fakeSpeciesService{listFn: func(_ context.Context, f species.Filter) (species.Page, error) {
		if f.Category == nil || *f.Category != species.CategoryFauna || f.Query != "cham" || f.Limit != 10 || f.Offset != 20 {
			t.Errorf("List() filter = %+v", f)
		}
		return species.Page{Items: []species.Species{chamois()}, Total: 21, Limit: 10, Offset: 20}, nil
	}}

	rec, env := serveSpecies(t, svc, "/api/v1/species?category=fauna&q=cham&limit=10&offset=20", "u-1")

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var page struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(env.Data, &page); err != nil || page.Total != 21 || len(page.Items) != 1 {
		t.Fatalf("data = %s (err %v)", env.Data, err)
	}
	item := page.Items[0]
	if item["scientific_name"] != "Rupicapra rupicapra" || item["category"] != "fauna" || item["gbif_taxon_key"] != float64(2441116) {
		t.Fatalf("item = %v", item)
	}
	taxonomy, _ := item["taxonomy"].(map[string]any)
	if taxonomy["kingdom"] != "Animalia" || taxonomy["genus"] != "Rupicapra" || taxonomy["order"] != nil {
		t.Fatalf("taxonomy = %v, want known ranks set and unknown ones null", taxonomy)
	}
	if item["created_at"] != "2026-10-29T10:00:00Z" {
		t.Fatalf("created_at = %v, want a UTC date", item["created_at"])
	}
}

func TestSpeciesHandler_List_DefaultsAreLeftToTheService(t *testing.T) {
	svc := &fakeSpeciesService{listFn: func(_ context.Context, f species.Filter) (species.Page, error) {
		if f.Category != nil || f.Query != "" || f.Limit != 0 || f.Offset != 0 {
			t.Errorf("List() filter = %+v, want the zero filter", f)
		}
		return species.Page{Items: []species.Species{}, Limit: species.DefaultLimit}, nil
	}}

	rec, env := serveSpecies(t, svc, "/api/v1/species", "u-1")

	if rec.Code != nethttp.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if items, ok := decodeData(t, env)["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("items = %v, want an empty array", decodeData(t, env)["items"])
	}
}

func TestSpeciesHandler_List_InvalidQuery_Returns400(t *testing.T) {
	for name, path := range map[string]string{
		"unknown category": "/api/v1/species?category=fungi",
		"zero limit":       "/api/v1/species?limit=0",
		"limit over 100":   "/api/v1/species?limit=101",
		"negative offset":  "/api/v1/species?offset=-1",
	} {
		t.Run(name, func(t *testing.T) {
			svc := &fakeSpeciesService{listFn: func(context.Context, species.Filter) (species.Page, error) {
				t.Fatal("the service must not be called")
				return species.Page{}, nil
			}}

			rec, env := serveSpecies(t, svc, path, "u-1")

			if rec.Code != nethttp.StatusBadRequest || env.Error == nil || env.Error.Code != "VALIDATION_ERROR" {
				t.Fatalf("status = %d, error = %+v, want 400 VALIDATION_ERROR", rec.Code, env.Error)
			}
		})
	}
}

func TestSpeciesHandler_Get(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		svc := &fakeSpeciesService{getFn: func(_ context.Context, id string) (species.Species, error) {
			if id != "s-1" {
				t.Errorf("Get(%q)", id)
			}
			return chamois(), nil
		}}

		rec, env := serveSpecies(t, svc, "/api/v1/species/s-1", "u-1")

		if rec.Code != nethttp.StatusOK || decodeData(t, env)["common_name"] != "Chamois" {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("not found", func(t *testing.T) {
		svc := &fakeSpeciesService{getFn: func(context.Context, string) (species.Species, error) {
			return species.Species{}, species.ErrNotFound
		}}

		rec, env := serveSpecies(t, svc, "/api/v1/species/missing", "u-1")

		if rec.Code != nethttp.StatusNotFound || env.Error == nil || env.Error.Code != "NOT_FOUND" {
			t.Fatalf("status = %d, error = %+v, want 404 NOT_FOUND", rec.Code, env.Error)
		}
	})
}

func TestSpeciesRoutes_RequireAuthentication(t *testing.T) {
	srv, err := NewServer(Deps{
		Users:   NewUserHandler(&fakeUserService{}),
		Auth:    noopAuthRoutes{},
		Species: NewSpeciesHandler(&fakeSpeciesService{}),
		// Rejects every request, as Authenticate does without a token.
		Authenticate: func(c *gin.Context) { response.Error(c, errAuthenticationRequired) },
	})
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	for _, path := range []string{"/api/v1/species", "/api/v1/species/s-1"} {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, path, nil))

		if rec.Code != nethttp.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", path, rec.Code)
		}
	}
}
