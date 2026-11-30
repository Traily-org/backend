package species

import (
	"context"
	"errors"
	"testing"
)

type fakeRepository struct {
	filter Filter
	listed bool
	err    error
}

func (f *fakeRepository) GetByID(_ context.Context, id string) (Species, error) {
	if f.err != nil {
		return Species{}, f.err
	}
	return Species{ID: id}, nil
}

func (f *fakeRepository) List(_ context.Context, flt Filter) (Page, error) {
	f.filter, f.listed = flt, true
	if f.err != nil {
		return Page{}, f.err
	}
	return Page{Limit: flt.Limit, Offset: flt.Offset}, nil
}

func TestService_List_NormalizesTheFilter(t *testing.T) {
	flora := CategoryFlora
	tests := []struct {
		name       string
		in         Filter
		wantLimit  int
		wantOffset int
		wantQuery  string
	}{
		{"defaults", Filter{}, DefaultLimit, 0, ""},
		{"kept", Filter{Limit: 50, Offset: 10, Query: "orchis"}, 50, 10, "orchis"},
		{"over the max", Filter{Limit: MaxLimit + 1}, MaxLimit, 0, ""},
		{"negative", Filter{Limit: -1, Offset: -5}, DefaultLimit, 0, ""},
		{"query trimmed", Filter{Query: "  lys  ", Category: &flora}, DefaultLimit, 0, "lys"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{}

			if _, err := NewService(repo).List(context.Background(), tt.in); err != nil {
				t.Fatalf("List() error = %v", err)
			}
			if repo.filter.Limit != tt.wantLimit || repo.filter.Offset != tt.wantOffset || repo.filter.Query != tt.wantQuery {
				t.Fatalf("repository received %+v, want limit %d offset %d query %q", repo.filter, tt.wantLimit, tt.wantOffset, tt.wantQuery)
			}
		})
	}
}

func TestService_List_RejectsAnUnknownCategory(t *testing.T) {
	repo := &fakeRepository{}
	mushroom := Category("fungi")

	_, err := NewService(repo).List(context.Background(), Filter{Category: &mushroom})

	if !errors.Is(err, ErrInvalidCategory) {
		t.Fatalf("List() error = %v, want %v", err, ErrInvalidCategory)
	}
	if repo.listed {
		t.Fatal("the repository must not be queried with an invalid filter")
	}
}

func TestService_Get(t *testing.T) {
	got, err := NewService(&fakeRepository{}).Get(context.Background(), "s-1")
	if err != nil || got.ID != "s-1" {
		t.Fatalf("Get() = %+v, %v", got, err)
	}

	if _, err := NewService(&fakeRepository{err: ErrNotFound}).Get(context.Background(), "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get() error = %v, want %v", err, ErrNotFound)
	}
}
