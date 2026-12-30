//go:build integration

package http_test

import (
	"context"
	"encoding/json"
	nethttp "net/http"
	"testing"

	"github.com/traily-org/server/internal/domain/user"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/speciesref"
)

// Once the list is imported, the app can browse it and record what the
// identification named.
func TestSpeciesImport_ServesHerbarium(t *testing.T) {
	f := newPhotoFlow(t)
	refs, err := speciesref.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := postgres.NewSpeciesRepository(f.pool).ImportReference(context.Background(), refs); err != nil {
		t.Fatalf("ImportReference() error = %v", err)
	}
	_, alice := f.signUp("alice", user.RoleUser)

	for query, want := range map[string]int{
		"?category=flora":             len(refs),
		"?category=fauna":             0,
		"?category=insect":            0,
		"?q=p%C3%A2querette%20vivace": 1,
	} {
		status, env := f.call(nethttp.MethodGet, "/api/v1/species"+query, alice, "")
		expectStatus(t, "list species "+query, status, nethttp.StatusOK)
		var page struct {
			Total int `json:"total"`
		}
		if err := json.Unmarshal(env.Data, &page); err != nil || page.Total != want {
			t.Errorf("species%s: total = %d (err %v), want %d", query, page.Total, err, want)
		}
	}

	photo := f.confirmedPhoto(alice)
	status, env := f.call(nethttp.MethodPost, "/api/v1/observations", alice, `{
		"photo_id": "`+photo+`",
		"scientific_name": "bellis perennis",
		"location": {"longitude": 6.1294, "latitude": 45.8992}
	}`)
	expectStatus(t, "create observation", status, nethttp.StatusCreated)
	if o := decodeObservation(t, env.Data); o.Species == nil || o.Species.CommonName != "Pâquerette vivace" {
		t.Errorf("observation = %+v, want the imported daisy", o)
	}
}
