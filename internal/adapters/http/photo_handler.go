package http

import (
	"context"
	nethttp "net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/traily-org/server/internal/adapters/http/middleware"
	"github.com/traily-org/server/internal/adapters/http/response"
	"github.com/traily-org/server/internal/domain/photo"
)

// photoService is the subset of the photo domain service used by
// PhotoHandler.
type photoService interface {
	RequestUpload(ctx context.Context, userID, id string, size int64, takenAt *time.Time) (photo.Upload, error)
	Confirm(ctx context.Context, userID, id string) (photo.Confirmation, error)
}

// PhotoHandler serves the /photos endpoints. Every endpoint expects the
// authentication middleware to have run before it.
type PhotoHandler struct {
	service photoService
}

// NewPhotoHandler returns a PhotoHandler backed by service.
func NewPhotoHandler(service photoService) *PhotoHandler {
	return &PhotoHandler{service: service}
}

// uploadURLRequest is the payload of POST /photos/upload-url. The app
// generates the ID, so a retried request targets the same photo.
type uploadURLRequest struct {
	ID        string     `json:"id" binding:"required,uuid4"`
	SizeBytes int64      `json:"size_bytes" binding:"required,min=1"`
	TakenAt   *time.Time `json:"taken_at"`
}

// uploadURLResponse tells the app where to PUT the file. The PUT must send
// exactly size_bytes bytes before expires_at.
type uploadURLResponse struct {
	PhotoID   string    `json:"photo_id"`
	UploadURL string    `json:"upload_url"`
	ExpiresAt time.Time `json:"expires_at"`
}

// photoResponse is the representation of a photo for its owner. Dates are
// UTC.
type photoResponse struct {
	ID          string     `json:"id"`
	TakenAt     *time.Time `json:"taken_at,omitempty"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// confirmResponse is the confirmed photo with its species identification,
// null when the AI is unavailable.
type confirmResponse struct {
	photoResponse
	Identification *identificationResponse `json:"identification"`
}

// identificationResponse is the AI answer. Species is null when the AI
// abstains; the app then shows alternatives[0] as a suggestion.
type identificationResponse struct {
	Species       *string               `json:"species"`
	CommonName    *string               `json:"common_name"`
	Confidence    float64               `json:"confidence"`
	Abstained     bool                  `json:"abstained"`
	AbstainReason *string               `json:"abstain_reason"`
	Alternatives  []alternativeResponse `json:"alternatives"`
}

type alternativeResponse struct {
	Species    string  `json:"species"`
	CommonName *string `json:"common_name"`
	Score      float64 `json:"score"`
}

func newConfirmResponse(c photo.Confirmation) confirmResponse {
	resp := confirmResponse{photoResponse: newPhotoResponse(c.Photo)}
	if id := c.Identification; id != nil {
		alternatives := make([]alternativeResponse, 0, len(id.Alternatives))
		for _, a := range id.Alternatives {
			alternatives = append(alternatives, alternativeResponse{Species: a.Species, CommonName: a.CommonName, Score: a.Score})
		}
		resp.Identification = &identificationResponse{
			Species:       id.Species,
			CommonName:    id.CommonName,
			Confidence:    id.Confidence,
			Abstained:     id.Abstained,
			AbstainReason: id.AbstainReason,
			Alternatives:  alternatives,
		}
	}
	return resp
}

func newPhotoResponse(p photo.Photo) photoResponse {
	return photoResponse{
		ID:          p.ID,
		TakenAt:     utc(p.TakenAt),
		ConfirmedAt: utc(p.ConfirmedAt),
		CreatedAt:   p.CreatedAt.UTC(),
	}
}

// RequestUpload handles POST /photos/upload-url.
func (h *PhotoHandler) RequestUpload(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	var req uploadURLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	up, err := h.service.RequestUpload(c.Request.Context(), userID, req.ID, req.SizeBytes, req.TakenAt)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.JSON(c, nethttp.StatusOK, uploadURLResponse{
		PhotoID:   up.Photo.ID,
		UploadURL: up.URL,
		ExpiresAt: up.ExpiresAt.UTC(),
	})
}

// Confirm handles PATCH /photos/:id/confirm, called once the PUT succeeded.
// It answers with the species identified by the AI.
func (h *PhotoHandler) Confirm(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	confirmation, err := h.service.Confirm(c.Request.Context(), userID, c.Param("id"))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.JSON(c, nethttp.StatusOK, newConfirmResponse(confirmation))
}

// utc returns t in UTC, keeping nil as nil.
func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
