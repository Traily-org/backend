package http

import (
	"context"
	nethttp "net/http"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gin-gonic/gin"

	"github.com/traily-org/server/internal/adapters/http/middleware"
	"github.com/traily-org/server/internal/adapters/http/response"
	"github.com/traily-org/server/internal/domain/photo"
)

// photoService is the subset of the photo service used by PhotoHandler.
type photoService interface {
	RequestUpload(ctx context.Context, req photo.UploadRequest) (photo.Photo, photo.Upload, error)
	ConfirmAndIdentify(ctx context.Context, userID, id string) (photo.Confirmation, error)
}

// PhotoHandler serves the /photos endpoints.
type PhotoHandler struct {
	service photoService
}

// NewPhotoHandler returns a PhotoHandler backed by service.
func NewPhotoHandler(service photoService) *PhotoHandler {
	return &PhotoHandler{service: service}
}

// RequestUpload handles POST /photos. It records a pending photo of the
// authenticated user and returns the presigned request that uploads its file
// straight to the object storage.
func (h *PhotoHandler) RequestUpload(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	var req requestUploadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BindError(c, err)
		return
	}

	p, upload, err := h.service.RequestUpload(c.Request.Context(), photo.UploadRequest{
		UserID:      userID,
		ContentType: photo.ContentType(req.ContentType),
		SizeBytes:   req.SizeBytes,
	})
	if err != nil {
		response.Error(c, err)
		return
	}

	response.JSON(c, nethttp.StatusCreated, photoUploadResponse{
		Photo:  newPhotoResponse(p),
		Upload: newUploadResponse(upload),
	})
}

// Confirm handles POST /photos/:id/confirm, sent by the client once the file
// is uploaded. Only the owner of the photo can confirm it. The answer also
// holds the species identification, null when the AI is off or failed: the
// photo stays confirmed either way. Only the first confirmation calls the
// AI: confirming again answers the photo with a null identification.
func (h *PhotoHandler) Confirm(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	confirmation, err := h.service.ConfirmAndIdentify(c.Request.Context(), userID, c.Param("id"))
	if err != nil {
		response.Error(c, err)
		return
	}
	if confirmation.IdentifyErr != nil {
		log.Warn("species identification unavailable", "photo_id", confirmation.Photo.ID, "err", confirmation.IdentifyErr)
	}

	response.JSON(c, nethttp.StatusOK, newConfirmResponse(confirmation.Photo, confirmation.Identification))
}

// requestUploadRequest is the payload of POST /photos. The content type and
// size are checked by the photo domain, which owns their limits.
type requestUploadRequest struct {
	ContentType string `json:"content_type" binding:"required"`
	SizeBytes   int64  `json:"size_bytes" binding:"required"`
}

// photoResponse is the representation of a photo. Dates are UTC.
type photoResponse struct {
	ID          string     `json:"id"`
	UserID      string     `json:"user_id"`
	StorageKey  string     `json:"storage_key"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

func newPhotoResponse(p photo.Photo) photoResponse {
	return photoResponse{
		ID:          p.ID,
		UserID:      p.UserID,
		StorageKey:  p.StorageKey,
		ConfirmedAt: utcPtr(p.ConfirmedAt),
		CreatedAt:   p.CreatedAt.UTC(),
	}
}

// confirmResponse is the response of POST /photos/:id/confirm: the photo and
// its species identification.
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

func newConfirmResponse(p photo.Photo, id *photo.Identification) confirmResponse {
	resp := confirmResponse{photoResponse: newPhotoResponse(p)}
	if id == nil {
		return resp
	}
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
	return resp
}

// uploadResponse tells the client how to upload the file: a request with
// method to url, carrying exactly headers, before expires_at.
type uploadResponse struct {
	Method    string            `json:"method"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expires_at"`
}

func newUploadResponse(u photo.Upload) uploadResponse {
	return uploadResponse{
		Method:    u.Method,
		URL:       u.URL,
		Headers:   u.Headers,
		ExpiresAt: u.ExpiresAt.UTC(),
	}
}

// photoUploadResponse is the response of POST /photos.
type photoUploadResponse struct {
	Photo  photoResponse  `json:"photo"`
	Upload uploadResponse `json:"upload"`
}
