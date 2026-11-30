package species

import (
	"context"
	"strings"
)

// Service reads the species reference.
type Service struct {
	repo Repository
}

// NewService returns a Service backed by repo.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// Get returns the species identified by id, or ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (Species, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of species sorted by common name. An out-of-range limit
// is replaced by DefaultLimit or MaxLimit, a negative offset by 0, and the
// query is trimmed.
func (s *Service) List(ctx context.Context, f Filter) (Page, error) {
	if f.Category != nil && !f.Category.Valid() {
		return Page{}, ErrInvalidCategory
	}
	f.Query = strings.TrimSpace(f.Query)
	switch {
	case f.Limit <= 0:
		f.Limit = DefaultLimit
	case f.Limit > MaxLimit:
		f.Limit = MaxLimit
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	return s.repo.List(ctx, f)
}
