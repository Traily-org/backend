package http

import (
	"context"
	nethttp "net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/traily-org/server/internal/adapters/http/response"
	"github.com/traily-org/server/internal/domain/species"
)

// speciesService is the subset of the species service used by SpeciesHandler.
type speciesService interface {
	Get(ctx context.Context, id string) (species.Species, error)
	List(ctx context.Context, f species.Filter) (species.Page, error)
}

// SpeciesHandler serves the /species endpoints, the read-only species
// reference.
type SpeciesHandler struct {
	service speciesService
}

// NewSpeciesHandler returns a SpeciesHandler backed by service.
func NewSpeciesHandler(service speciesService) *SpeciesHandler {
	return &SpeciesHandler{service: service}
}

// List handles GET /species: species sorted by common name, optionally
// filtered by category and by a query on their names.
func (h *SpeciesHandler) List(c *gin.Context) {
	var q listSpeciesQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		response.BindError(c, err)
		return
	}

	filter := species.Filter{Query: q.Query}
	if q.Category != "" {
		category := species.Category(q.Category)
		filter.Category = &category
	}
	if q.Limit != nil {
		filter.Limit = *q.Limit
	}
	if q.Offset != nil {
		filter.Offset = *q.Offset
	}

	page, err := h.service.List(c.Request.Context(), filter)
	if err != nil {
		response.Error(c, err)
		return
	}

	items := make([]speciesResponse, len(page.Items))
	for i, s := range page.Items {
		items[i] = newSpeciesResponse(s)
	}
	response.JSON(c, nethttp.StatusOK, speciesListResponse{Items: items, Total: page.Total, Limit: page.Limit, Offset: page.Offset})
}

// Get handles GET /species/:id.
func (h *SpeciesHandler) Get(c *gin.Context) {
	s, err := h.service.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.JSON(c, nethttp.StatusOK, newSpeciesResponse(s))
}

// listSpeciesQuery is the query string of GET /species.
type listSpeciesQuery struct {
	Category string `form:"category" binding:"omitempty,oneof=flora fauna insect"`
	Query    string `form:"q" binding:"max=100"`
	// Pointers tell an omitted value from an explicit 0, which limit rejects.
	Limit  *int `form:"limit" binding:"omitempty,min=1,max=100"`
	Offset *int `form:"offset" binding:"omitempty,min=0"`
}

// taxonomyResponse is the classification of a species. Unknown ranks are null.
type taxonomyResponse struct {
	Kingdom *string `json:"kingdom"`
	Phylum  *string `json:"phylum"`
	Class   *string `json:"class"`
	Order   *string `json:"order"`
	Family  *string `json:"family"`
	Genus   *string `json:"genus"`
}

// speciesResponse is the representation of a species. Dates are UTC.
type speciesResponse struct {
	ID                string           `json:"id"`
	ScientificName    string           `json:"scientific_name"`
	CommonName        string           `json:"common_name"`
	Category          string           `json:"category"`
	Taxonomy          taxonomyResponse `json:"taxonomy"`
	Description       *string          `json:"description"`
	EthicalAdvice     *string          `json:"ethical_advice"`
	ProtectionLevel   string           `json:"protection_level"`
	Rarity            string           `json:"rarity"`
	ObservationMonths []int            `json:"observation_months"`
	ImageURL          *string          `json:"image_url"`
	GBIFTaxonKey      *int64           `json:"gbif_taxon_key"`
	INPNCdNom         *int             `json:"inpn_cd_nom"`
	CreatedAt         time.Time        `json:"created_at"`
	UpdatedAt         time.Time        `json:"updated_at"`
}

func newSpeciesResponse(s species.Species) speciesResponse {
	months := s.ObservationMonths
	if months == nil {
		months = []int{}
	}
	return speciesResponse{
		ID:             s.ID,
		ScientificName: s.ScientificName,
		CommonName:     s.CommonName,
		Category:       string(s.Category),
		Taxonomy: taxonomyResponse{
			Kingdom: s.Taxonomy.Kingdom,
			Phylum:  s.Taxonomy.Phylum,
			Class:   s.Taxonomy.Class,
			Order:   s.Taxonomy.Order,
			Family:  s.Taxonomy.Family,
			Genus:   s.Taxonomy.Genus,
		},
		Description:       s.Description,
		EthicalAdvice:     s.EthicalAdvice,
		ProtectionLevel:   string(s.ProtectionLevel),
		Rarity:            string(s.Rarity),
		ObservationMonths: months,
		ImageURL:          s.ImageURL,
		GBIFTaxonKey:      s.GBIFTaxonKey,
		INPNCdNom:         s.INPNCdNom,
		CreatedAt:         s.CreatedAt.UTC(),
		UpdatedAt:         s.UpdatedAt.UTC(),
	}
}

// speciesListResponse is a page of species with the total number of matches.
type speciesListResponse struct {
	Items  []speciesResponse `json:"items"`
	Total  int               `json:"total"`
	Limit  int               `json:"limit"`
	Offset int               `json:"offset"`
}
