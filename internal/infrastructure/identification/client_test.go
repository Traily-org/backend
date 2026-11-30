package identification

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClient_Identify_SendsPhotoAndDecodesAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/identify" {
			t.Errorf("path = %q, want /identify", r.URL.Path)
		}
		file, _, err := r.FormFile("photo")
		if err != nil {
			t.Fatalf("no photo part: %v", err)
		}
		data, _ := io.ReadAll(file)
		if string(data) != "jpeg bytes" || r.FormValue("trail_id") != "erdre" {
			t.Errorf("photo = %q, trail_id = %q", data, r.FormValue("trail_id"))
		}
		_, _ = io.WriteString(w, `{"species":"Bellis perennis","common_name":"Pâquerette","confidence":0.91,
			"abstained":false,"abstain_reason":null,
			"alternatives":[{"species":"Bellis perennis","common_name":"Pâquerette","score":0.91,"similarity":0.8}]}`)
	}))
	defer srv.Close()

	got, err := New(srv.URL).Identify(context.Background(), strings.NewReader("jpeg bytes"), "erdre")

	if err != nil {
		t.Fatalf("Identify() error = %v", err)
	}
	if *got.Species != "Bellis perennis" || *got.CommonName != "Pâquerette" || got.Confidence != 0.91 || len(got.Alternatives) != 1 {
		t.Errorf("Identify() = %+v", got)
	}
}

func TestClient_Identify_ErrorStatus_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no species list", http.StatusNotFound)
	}))
	defer srv.Close()

	if _, err := New(srv.URL).Identify(context.Background(), strings.NewReader("x"), ""); err == nil {
		t.Error("Identify() error = nil, want an error on 404")
	}
}
