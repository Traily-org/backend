package photo

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// Service handles the upload of photos.
type Service struct {
	repo       Repository
	storage    Storage
	identifier Identifier
}

// NewService returns a Service storing photos in repo and their files in
// storage.
func NewService(repo Repository, storage Storage) *Service {
	return &Service{repo: repo, storage: storage}
}

// RequestUpload records a pending photo for req.UserID and returns it with
// the presigned request to upload its file. The request only accepts a file
// of the declared media type and size, under the key chosen by the server.
func (s *Service) RequestUpload(ctx context.Context, req UploadRequest) (Photo, Upload, error) {
	if !req.ContentType.Valid() {
		return Photo{}, Upload{}, ErrUnsupportedContentType
	}
	if req.SizeBytes <= 0 || req.SizeBytes > MaxSizeBytes {
		return Photo{}, Upload{}, ErrInvalidSize
	}

	id := uuid.NewString()
	p, err := s.repo.Create(ctx, Photo{
		ID:         id,
		UserID:     req.UserID,
		StorageKey: StorageKey(req.UserID, id, req.ContentType),
	})
	if err != nil {
		return Photo{}, Upload{}, err
	}

	upload, err := s.storage.PresignUpload(ctx, p.StorageKey, req.ContentType, req.SizeBytes, UploadTTL)
	if err != nil {
		return Photo{}, Upload{}, err
	}

	return p, upload, nil
}

// Confirm marks the photo id of userID as uploaded, once its file is in the
// storage. Confirming an already confirmed photo returns it unchanged. A
// photo of another user is reported as ErrNotFound.
func (s *Service) Confirm(ctx context.Context, userID, id string) (Photo, error) {
	p, _, err := s.confirm(ctx, userID, id)
	return p, err
}

// confirm is Confirm, also reporting whether this call is the one that
// confirmed the photo.
func (s *Service) confirm(ctx context.Context, userID, id string) (Photo, bool, error) {
	p, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Photo{}, false, err
	}
	if p.UserID != userID {
		return Photo{}, false, ErrNotFound
	}
	if p.Confirmed() {
		return p, false, nil
	}

	obj, err := s.storage.Stat(ctx, p.StorageKey)
	if errors.Is(err, ErrObjectNotFound) {
		return Photo{}, false, ErrNotUploaded
	}
	if err != nil {
		return Photo{}, false, err
	}
	// The presigned URL already binds the size and media type; this guards
	// against an object written by other means.
	if obj.SizeBytes <= 0 || obj.SizeBytes > MaxSizeBytes || !ContentType(obj.ContentType).Valid() {
		return Photo{}, false, ErrUploadMismatch
	}

	return s.repo.Confirm(ctx, id)
}
