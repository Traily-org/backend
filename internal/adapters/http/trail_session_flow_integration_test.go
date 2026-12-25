//go:build integration

package http_test

import (
	"encoding/json"
	nethttp "net/http"
	"testing"

	"github.com/traily-org/server/internal/domain/user"
)

func TestTrailSessionFlow_FromStartToHistory(t *testing.T) {
	f := newPhotoFlow(t)
	_, alice := f.signUp("alice", user.RoleUser)
	_, bob := f.signUp("bob", user.RoleUser)
	const (
		id   = "7b0c5a52-6a53-4b8e-9b59-0d5c5a0c1f11"
		path = "/api/v1/trail-sessions/" + id
		end  = `{
			"started_at": "2026-10-20T09:00:00Z", "ended_at": "2026-10-20T12:00:00Z",
			"distance_meters": 8400.5, "moving_time_seconds": 9000,
			"path": {"type": "LineString", "coordinates": [[6.1294, 45.8992], [6.1301, 45.9004]]}
		}`
	)

	// The phone starts the hike, and sends the start twice.
	start := `{"started_at": "2026-10-20T09:00:00Z"}`
	status, _ := f.call(nethttp.MethodPut, path, alice, start)
	expectStatus(t, "start", status, nethttp.StatusCreated)
	status, _ = f.call(nethttp.MethodPut, path, alice, start)
	expectStatus(t, "start again", status, nethttp.StatusOK)
	status, _ = f.call(nethttp.MethodPut, path, bob, start)
	expectStatus(t, "same id for bob", status, nethttp.StatusConflict)

	// A species is seen on the way.
	photo := f.confirmedPhoto(alice)
	observe := `{"photo_id": "` + photo + `", "trail_session_id": "` + id + `", "location": {"longitude": 6.13, "latitude": 45.9}}`
	status, env := f.call(nethttp.MethodPost, "/api/v1/observations", alice, observe)
	expectStatus(t, "observation", status, nethttp.StatusCreated)
	var seen struct {
		ID             string  `json:"id"`
		TrailSessionID *string `json:"trail_session_id"`
	}
	if err := json.Unmarshal(env.Data, &seen); err != nil || seen.TrailSessionID == nil || *seen.TrailSessionID != id {
		t.Fatalf("observation = %s (err %v), want it linked to the hike", env.Data, err)
	}
	bobPhoto := f.confirmedPhoto(bob)
	status, _ = f.call(nethttp.MethodPost, "/api/v1/observations", bob, `{"photo_id": "`+bobPhoto+`", "trail_session_id": "`+id+`", "location": {"longitude": 6, "latitude": 45}}`)
	expectStatus(t, "observation on someone else's hike", status, nethttp.StatusBadRequest)

	// The end, sent twice, then the history and the detail.
	for _, step := range []string{"end", "end again"} {
		status, _ = f.call(nethttp.MethodPut, path, alice, end)
		expectStatus(t, step, status, nethttp.StatusOK)
	}
	status, env = f.call(nethttp.MethodGet, "/api/v1/users/me/trail-sessions", alice, "")
	expectStatus(t, "history", status, nethttp.StatusOK)
	var page struct {
		Items []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(env.Data, &page); err != nil || page.Total != 1 || page.Items[0].ID != id || page.Items[0].Status != "finished" {
		t.Fatalf("history = %s (err %v)", env.Data, err)
	}
	status, env = f.call(nethttp.MethodGet, path, alice, "")
	expectStatus(t, "detail", status, nethttp.StatusOK)
	var detail struct {
		Path struct {
			Coordinates [][]float64 `json:"coordinates"`
		} `json:"path"`
	}
	if err := json.Unmarshal(env.Data, &detail); err != nil || len(detail.Path.Coordinates) != 2 || detail.Path.Coordinates[0][0] != 6.1294 {
		t.Fatalf("detail = %s (err %v)", env.Data, err)
	}

	// Private until alice shares it.
	status, _ = f.call(nethttp.MethodGet, path, bob, "")
	expectStatus(t, "private hike seen by bob", status, nethttp.StatusNotFound)
	status, _ = f.call(nethttp.MethodPatch, path, bob, `{"visibility": "public"}`)
	expectStatus(t, "bob shares it", status, nethttp.StatusNotFound)
	status, _ = f.call(nethttp.MethodPatch, path, alice, `{"visibility": "public", "note": "Belle vue"}`)
	expectStatus(t, "alice shares it", status, nethttp.StatusOK)
	status, _ = f.call(nethttp.MethodGet, path, bob, "")
	expectStatus(t, "public hike seen by bob", status, nethttp.StatusOK)

	// Deleting the hike keeps what was seen.
	status, _ = f.call(nethttp.MethodDelete, path, alice, "")
	expectStatus(t, "delete", status, nethttp.StatusNoContent)
	status, _ = f.call(nethttp.MethodGet, path, alice, "")
	expectStatus(t, "deleted hike", status, nethttp.StatusNotFound)
	status, _ = f.call(nethttp.MethodGet, "/api/v1/observations/"+seen.ID, alice, "")
	expectStatus(t, "observation of the deleted hike", status, nethttp.StatusOK)
}
