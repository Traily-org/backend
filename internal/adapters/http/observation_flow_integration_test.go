//go:build integration

package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	nethttp "net/http"
	"testing"

	"github.com/traily-org/server/internal/domain/user"
)

type observationDTO struct {
	ID      string `json:"id"`
	Species *struct {
		ScientificName string `json:"scientific_name"`
		CommonName     string `json:"common_name"`
		Category       string `json:"category"`
	} `json:"species"`
	Location struct {
		Longitude float64 `json:"longitude"`
		Latitude  float64 `json:"latitude"`
	} `json:"location"`
	ValidationStatus string `json:"validation_status"`
	Visibility       string `json:"visibility"`
}

// confirmedPhoto uploads a photo for token straight to the storage, confirms
// it, and returns its ID: the path the app takes before recording an
// observation.
func (f *reportFlow) confirmedPhoto(token string) string {
	f.t.Helper()

	body := bytes.Repeat([]byte{0xFF, 0xD8}, 256)
	up := f.requestUpload(token, len(body))
	uploadToStorage(f.t, up, body)
	status, _ := f.call(nethttp.MethodPost, "/api/v1/photos/"+up.Photo.ID+"/confirm", token, "")
	expectStatus(f.t, "confirm photo", status, nethttp.StatusOK)
	return up.Photo.ID
}

func (f *reportFlow) insertSpecies(scientific, common, category string) {
	f.t.Helper()

	_, err := f.pool.Exec(context.Background(),
		`INSERT INTO species (scientific_name, common_name, category) VALUES ($1, $2, $3::species_category)`,
		scientific, common, category)
	if err != nil {
		f.t.Fatalf("insert species: %v", err)
	}
}

func decodeObservation(t *testing.T, raw json.RawMessage) observationDTO {
	t.Helper()

	var o observationDTO
	if err := json.Unmarshal(raw, &o); err != nil {
		t.Fatalf("decode observation %s: %v", raw, err)
	}
	return o
}

func TestObservationFlow_FromPhotoToHerbarium(t *testing.T) {
	f := newPhotoFlow(t)
	f.insertSpecies("Bellis perennis", "Pâquerette", "flora")
	f.insertSpecies("Marmota marmota", "Marmotte", "fauna")
	_, alice := f.signUp("alice", user.RoleUser)
	_, bob := f.signUp("bob", user.RoleUser)
	photo := f.confirmedPhoto(alice)

	// The app records the species the identification named.
	status, env := f.call(nethttp.MethodPost, "/api/v1/observations", alice, `{
		"photo_id": "`+photo+`",
		"scientific_name": "bellis perennis",
		"location": {"longitude": 6.1294, "latitude": 45.8992},
		"confidence": 0.93,
		"visibility": "private"
	}`)
	expectStatus(t, "create observation", status, nethttp.StatusCreated)
	created := decodeObservation(t, env.Data)
	if created.Species == nil || created.Species.CommonName != "Pâquerette" || created.ValidationStatus != "pending" {
		t.Fatalf("created = %+v", created)
	}
	if created.Location.Longitude != 6.1294 || created.Location.Latitude != 45.8992 {
		t.Fatalf("location = %+v", created.Location)
	}

	status, _ = f.call(nethttp.MethodPost, "/api/v1/observations", alice, `{"photo_id": "`+photo+`", "location": {"longitude": 6, "latitude": 45}}`)
	expectStatus(t, "same photo again", status, nethttp.StatusConflict)

	status, _ = f.call(nethttp.MethodPost, "/api/v1/observations", bob, `{"photo_id": "`+photo+`", "location": {"longitude": 6, "latitude": 45}}`)
	expectStatus(t, "someone else's photo", status, nethttp.StatusNotFound)

	// Herbarium and bestiary.
	status, env = f.call(nethttp.MethodGet, "/api/v1/users/me/observations?category=flora", alice, "")
	expectStatus(t, "herbarium", status, nethttp.StatusOK)
	var page struct {
		Items []observationDTO `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(env.Data, &page); err != nil || page.Total != 1 || page.Items[0].ID != created.ID {
		t.Fatalf("herbarium = %s (err %v), want the daisy", env.Data, err)
	}
	status, env = f.call(nethttp.MethodGet, "/api/v1/users/me/observations?category=fauna", alice, "")
	expectStatus(t, "bestiary", status, nethttp.StatusOK)
	if err := json.Unmarshal(env.Data, &page); err != nil || page.Total != 0 {
		t.Fatalf("bestiary = %s (err %v), want empty", env.Data, err)
	}

	// A private observation is hidden from others, a public one is not.
	status, _ = f.call(nethttp.MethodGet, "/api/v1/observations/"+created.ID, bob, "")
	expectStatus(t, "private observation seen by bob", status, nethttp.StatusNotFound)
	status, env = f.call(nethttp.MethodPatch, "/api/v1/observations/"+created.ID, alice, `{"visibility": "public", "scientific_name": "Marmota marmota"}`)
	expectStatus(t, "make public and fix the species", status, nethttp.StatusOK)
	updated := decodeObservation(t, env.Data)
	if updated.Visibility != "public" || updated.Species == nil || updated.Species.Category != "fauna" {
		t.Fatalf("updated = %+v", updated)
	}
	status, _ = f.call(nethttp.MethodGet, "/api/v1/observations/"+created.ID, bob, "")
	expectStatus(t, "public observation seen by bob", status, nethttp.StatusOK)

	// Only the author changes or deletes it.
	status, _ = f.call(nethttp.MethodPatch, "/api/v1/observations/"+created.ID, bob, `{"visibility": "private"}`)
	expectStatus(t, "bob changes it", status, nethttp.StatusNotFound)
	status, _ = f.call(nethttp.MethodDelete, "/api/v1/observations/"+created.ID, bob, "")
	expectStatus(t, "bob deletes it", status, nethttp.StatusNotFound)
	status, _ = f.call(nethttp.MethodDelete, "/api/v1/observations/"+created.ID, alice, "")
	expectStatus(t, "alice deletes it", status, nethttp.StatusNoContent)
	status, _ = f.call(nethttp.MethodGet, "/api/v1/observations/"+created.ID, alice, "")
	expectStatus(t, "deleted observation", status, nethttp.StatusNotFound)
}

func TestObservationFlow_RejectsUnusablePhotosAndSpecies(t *testing.T) {
	f := newPhotoFlow(t)
	_, alice := f.signUp("alice", user.RoleUser)
	pending := f.requestUpload(alice, 16)
	confirmed := f.confirmedPhoto(alice)

	status, env := f.call(nethttp.MethodPost, "/api/v1/observations", alice, `{"photo_id": "`+pending.Photo.ID+`", "location": {"longitude": 6, "latitude": 45}}`)
	expectStatus(t, "photo not uploaded", status, nethttp.StatusConflict)
	if env.Error == nil || env.Error.Code != "CONFLICT" {
		t.Fatalf("error = %+v", env.Error)
	}

	status, _ = f.call(nethttp.MethodPost, "/api/v1/observations", alice, `{"photo_id": "`+confirmed+`", "scientific_name": "Licornus magicus", "location": {"longitude": 6, "latitude": 45}}`)
	expectStatus(t, "species not in the reference", status, nethttp.StatusBadRequest)

	status, env = f.call(nethttp.MethodPost, "/api/v1/observations", alice, `{"photo_id": "`+confirmed+`", "location": {"longitude": 6, "latitude": 45}}`)
	expectStatus(t, "unknown species is allowed", status, nethttp.StatusCreated)
	if o := decodeObservation(t, env.Data); o.Species != nil || o.Visibility != "public" {
		t.Fatalf("observation = %+v, want no species and public by default", o)
	}
}
