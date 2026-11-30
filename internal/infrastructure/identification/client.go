// Package identification calls the species identification service of the IA
// repository (POST /identify, internal network only).
package identification

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/traily-org/server/internal/domain/photo"
)

// timeout bounds one identification: the target is under 5 s for 95% of
// requests (story 8.2), the first call also loads the model.
const timeout = 30 * time.Second

// Client is a photo.Identifier talking to the IA service over HTTP.
type Client struct {
	url  string
	http *http.Client
}

// New returns a Client posting to baseURL + "/identify".
func New(baseURL string) *Client {
	return &Client{url: baseURL + "/identify", http: &http.Client{Timeout: timeout}}
}

// response mirrors the IA's IdentifyResponse.
type response struct {
	Species       *string `json:"species"`
	CommonName    *string `json:"common_name"`
	Confidence    float64 `json:"confidence"`
	Abstained     bool    `json:"abstained"`
	AbstainReason *string `json:"abstain_reason"`
	Alternatives  []struct {
		Species    string  `json:"species"`
		CommonName *string `json:"common_name"`
		Score      float64 `json:"score"`
	} `json:"alternatives"`
}

// Identify sends the photo, and trailID when set, as a multipart form.
func (c *Client) Identify(ctx context.Context, file io.Reader, trailID string) (photo.Identification, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("photo", "photo.jpg")
	if err != nil {
		return photo.Identification{}, err
	}
	if _, err := io.Copy(part, file); err != nil {
		return photo.Identification{}, fmt.Errorf("read photo: %w", err)
	}
	if trailID != "" {
		if err := form.WriteField("trail_id", trailID); err != nil {
			return photo.Identification{}, err
		}
	}
	if err := form.Close(); err != nil {
		return photo.Identification{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, &body)
	if err != nil {
		return photo.Identification{}, err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := c.http.Do(req)
	if err != nil {
		return photo.Identification{}, fmt.Errorf("call identify: %w", err)
	}
	defer func() { _ = resp.Body.Close() }() // body fully read or abandoned: nothing to recover
	if resp.StatusCode != http.StatusOK {
		return photo.Identification{}, fmt.Errorf("identify returned %s", resp.Status)
	}

	var r response
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return photo.Identification{}, fmt.Errorf("decode identify response: %w", err)
	}
	result := photo.Identification{
		Species:       r.Species,
		CommonName:    r.CommonName,
		Confidence:    r.Confidence,
		Abstained:     r.Abstained,
		AbstainReason: r.AbstainReason,
	}
	for _, a := range r.Alternatives {
		result.Alternatives = append(result.Alternatives, photo.Alternative{Species: a.Species, CommonName: a.CommonName, Score: a.Score})
	}
	return result, nil
}
