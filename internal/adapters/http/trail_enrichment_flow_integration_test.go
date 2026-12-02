//go:build integration

package http_test

import (
	"bytes"
	"encoding/json"
	"io"
	nethttp "net/http"
	"testing"

	"github.com/traily-org/server/internal/domain/user"
)

// uploadedPhoto uploads body for token straight to the storage, confirms
// it, and returns its ID.
func (f *reportFlow) uploadedPhoto(token string, body []byte) string {
	f.t.Helper()

	up := f.requestUpload(token, len(body))
	uploadToStorage(f.t, up, body)
	status, _ := f.call(nethttp.MethodPost, "/api/v1/photos/"+up.Photo.ID+"/confirm", token, "")
	expectStatus(f.t, "confirm photo", status, nethttp.StatusOK)
	return up.Photo.ID
}

func fetch(t *testing.T, url string) []byte {
	t.Helper()

	resp, err := nethttp.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != nethttp.StatusOK {
		t.Fatalf("GET photo status = %d", resp.StatusCode)
	}
	return body
}

type enrichedTrail struct {
	ID         string  `json:"id"`
	Location   *string `json:"location"`
	CoverPhoto *struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	} `json:"cover_photo"`
	Creator *struct {
		ID          string  `json:"id"`
		DisplayName *string `json:"display_name"`
	} `json:"creator"`
}

const trailPath = `"path": {"type": "LineString", "coordinates": [[6.03, 45.75], [6.05, 45.77]]}`

func TestTrailFlow_CoverCreatorAndWaypoints(t *testing.T) {
	f := newPhotoFlow(t)
	aliceID, alice := f.signUp("alice", user.RoleUser)
	_, bob := f.signUp("bob", user.RoleUser)
	coverBytes := bytes.Repeat([]byte{0xFF, 0xD8, 0x01}, 300)
	cover := f.uploadedPhoto(alice, coverBytes)
	status, _ := f.call(nethttp.MethodPut, "/api/v1/users/me", alice, `{"email": "alice@example.com", "name": "alice", "display_name": "Alice R."}`)
	expectStatus(t, "set display name", status, nethttp.StatusOK)

	status, env := f.call(nethttp.MethodPost, "/api/v1/trails", alice, `{
		"name": "Tour du Semnoz", "location": "Semnoz", "cover_photo_id": "`+cover+`",
		"distance_meters": 11200, "elevation_gain_meters": 620, "elevation_loss_meters": 620, `+trailPath+`}`)
	expectStatus(t, "create trail", status, nethttp.StatusCreated)
	var created enrichedTrail
	if err := json.Unmarshal(env.Data, &created); err != nil {
		t.Fatalf("decode trail: %v", err)
	}

	// Another user sees the area, the creator and a readable cover.
	status, env = f.call(nethttp.MethodGet, "/api/v1/trails/"+created.ID, bob, "")
	expectStatus(t, "bob reads the trail", status, nethttp.StatusOK)
	var seen enrichedTrail
	if err := json.Unmarshal(env.Data, &seen); err != nil {
		t.Fatalf("decode trail: %v", err)
	}
	if seen.Location == nil || *seen.Location != "Semnoz" {
		t.Fatalf("location = %v", seen.Location)
	}
	if seen.Creator == nil || seen.Creator.ID != aliceID || seen.Creator.DisplayName == nil || *seen.Creator.DisplayName != "Alice R." {
		t.Fatalf("creator = %+v", seen.Creator)
	}
	if seen.CoverPhoto == nil || seen.CoverPhoto.ID != cover || !bytes.Equal(fetch(t, seen.CoverPhoto.URL), coverBytes) {
		t.Fatalf("cover = %+v, want a URL reading the uploaded photo", seen.CoverPhoto)
	}

	// Points of interest: added by the creator only, read by everyone.
	poiBytes := bytes.Repeat([]byte{0x42}, 128)
	poiPhoto := f.uploadedPhoto(alice, poiBytes)
	status, _ = f.call(nethttp.MethodPost, "/api/v1/trails/"+created.ID+"/waypoints", alice,
		`{"label": "Belvédère", "description": "Vue sur le lac", "location": {"longitude": 6.04, "latitude": 45.76}, "photo_id": "`+poiPhoto+`"}`)
	expectStatus(t, "alice adds a waypoint", status, nethttp.StatusCreated)
	status, _ = f.call(nethttp.MethodPost, "/api/v1/trails/"+created.ID+"/waypoints", alice,
		`{"label": "Crêt de Châtillon", "location": {"longitude": 6.05, "latitude": 45.77}}`)
	expectStatus(t, "alice adds a second waypoint", status, nethttp.StatusCreated)
	status, env = f.call(nethttp.MethodPost, "/api/v1/trails/"+created.ID+"/waypoints", bob,
		`{"label": "Mon spot", "location": {"longitude": 6.04, "latitude": 45.76}}`)
	expectStatus(t, "bob adds a waypoint", status, nethttp.StatusForbidden)

	status, env = f.call(nethttp.MethodGet, "/api/v1/trails/"+created.ID+"/waypoints", bob, "")
	expectStatus(t, "bob reads the waypoints", status, nethttp.StatusOK)
	var waypoints []struct {
		Label string `json:"label"`
		Order int    `json:"order"`
		Photo *struct {
			URL string `json:"url"`
		} `json:"photo"`
	}
	if err := json.Unmarshal(env.Data, &waypoints); err != nil || len(waypoints) != 2 {
		t.Fatalf("waypoints = %s (err %v)", env.Data, err)
	}
	if waypoints[0].Label != "Belvédère" || waypoints[0].Order != 0 || waypoints[1].Order != 1 || waypoints[1].Photo != nil {
		t.Fatalf("waypoints = %+v", waypoints)
	}
	if waypoints[0].Photo == nil || !bytes.Equal(fetch(t, waypoints[0].Photo.URL), poiBytes) {
		t.Fatalf("waypoint photo = %+v, want a URL reading it", waypoints[0].Photo)
	}
}

func TestTrailFlow_RejectsSomeoneElsesPhotosAndHidesDrafts(t *testing.T) {
	f := newPhotoFlow(t)
	_, alice := f.signUp("alice", user.RoleUser)
	_, bob := f.signUp("bob", user.RoleUser)
	bobsPhoto := f.uploadedPhoto(bob, []byte("bob's photo"))

	status, env := f.call(nethttp.MethodPost, "/api/v1/trails", alice, `{
		"name": "Brouillon", "cover_photo_id": "`+bobsPhoto+`", "is_published": false,
		"distance_meters": 1, "elevation_gain_meters": 0, "elevation_loss_meters": 0, `+trailPath+`}`)
	expectStatus(t, "cover from someone else", status, nethttp.StatusBadRequest)

	status, env = f.call(nethttp.MethodPost, "/api/v1/trails", alice, `{
		"name": "Brouillon", "is_published": false,
		"distance_meters": 1, "elevation_gain_meters": 0, "elevation_loss_meters": 0, `+trailPath+`}`)
	expectStatus(t, "draft", status, nethttp.StatusCreated)
	var draft enrichedTrail
	if err := json.Unmarshal(env.Data, &draft); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if draft.CoverPhoto != nil || draft.Location != nil {
		t.Fatalf("draft = %+v, want no cover nor location", draft)
	}

	status, _ = f.call(nethttp.MethodGet, "/api/v1/trails/"+draft.ID+"/waypoints", bob, "")
	expectStatus(t, "bob reads the draft's waypoints", status, nethttp.StatusNotFound)
	status, _ = f.call(nethttp.MethodPost, "/api/v1/trails/"+draft.ID+"/waypoints", bob, `{"label": "x", "location": {"longitude": 6, "latitude": 45}}`)
	expectStatus(t, "bob adds to the draft", status, nethttp.StatusNotFound)
	status, _ = f.call(nethttp.MethodPost, "/api/v1/trails/"+draft.ID+"/waypoints", alice,
		`{"label": "x", "location": {"longitude": 6, "latitude": 45}, "photo_id": "`+bobsPhoto+`"}`)
	expectStatus(t, "waypoint with someone else's photo", status, nethttp.StatusBadRequest)
}
