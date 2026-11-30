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

// photoService is the subset of the photo service used by PhotoHandler.
type photoService interface {
	RequestUpload(ctx context.Context, req photo.UploadRequest) (photo.Photo, photo.Upload, error)
	Confirm(ctx context.Context, userID, id string) (photo.Photo, error)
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
// is uploaded. Only the owner of the photo can confirm it.
func (h *PhotoHandler) Confirm(c *gin.Context) {
	userID, ok := middleware.UserID(c)
	if !ok {
		response.Error(c, errAuthenticationRequired)
		return
	}

	p, err := h.service.Confirm(c.Request.Context(), userID, c.Param("id"))
	if err != nil {
		response.Error(c, err)
		return
	}

	response.JSON(c, nethttp.StatusOK, newPhotoResponse(p))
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
