package photo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/charmbracelet/log"
)

const (
	// MaxSizeBytes is the largest photo accepted (10 MiB). The app compresses
	// photos to 1920 px, well under this limit.
	MaxSizeBytes = 10 << 20
	// UploadURLTTL is how long an upload URL stays valid.
	UploadURLTTL = 15 * time.Minute
)

// Upload is what the app needs to send a photo file.
type Upload struct {
	Photo     Photo
	URL       string
	ExpiresAt time.Time
}

// Confirmation is the result of Confirm. Identification is nil when the
// species identification is disabled or failed: the AI is optional, so the
// photo stays confirmed either way.
type Confirmation struct {
	Photo          Photo
	Identification *Identification
}

// Service implements the photo upload flow on top of a Repository, a Storage
// and an optional Identifier.
type Service struct {
	repo       Repository
	storage    Storage
	identifier Identifier
	now        func() time.Time
}

// NewService returns a Service backed by repo and storage. A nil identifier
// disables the species identification.
func NewService(repo Repository, storage Storage, identifier Identifier) *Service {
	return &Service{repo: repo, storage: storage, identifier: identifier, now: time.Now}
}

// RequestUpload registers the photo id for userID, if new, and returns a URL
// to PUT its file of size bytes. Calling it again for the same unconfirmed
// photo returns a fresh URL, so the app can retry safely.
func (s *Service) RequestUpload(ctx context.Context, userID, id string, size int64, takenAt *time.Time) (Upload, error) {
	if size < 1 || size > MaxSizeBytes {
		return Upload{}, ErrInvalidSize
	}

	p, err := s.repo.GetByID(ctx, id)
	switch {
	case errors.Is(err, ErrNotFound):
		p, err = s.repo.Create(ctx, Photo{
			ID:         id,
			UserID:     userID,
			StorageKey: storageKey(userID, id),
			TakenAt:    takenAt,
		})
		if err != nil {
			return Upload{}, err
		}
	case err != nil:
		return Upload{}, err
	case p.UserID != userID:
		return Upload{}, ErrNotFound
	case p.ConfirmedAt != nil:
		return Upload{}, ErrAlreadyConfirmed
	}

	expiresAt := s.now().Add(UploadURLTTL)
	url, err := s.storage.PresignUpload(ctx, p.StorageKey, size, UploadURLTTL)
	if err != nil {
		return Upload{}, err
	}
	return Upload{Photo: p, URL: url, ExpiresAt: expiresAt}, nil
}

// Confirm marks the photo of userID as uploaded once its file is in object
// storage, then identifies its species. Confirming again keeps the first
// confirmation date and identifies the photo again, so a retry still gets
// the answer.
func (s *Service) Confirm(ctx context.Context, userID, id string) (Confirmation, error) {
	p, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Confirmation{}, err
	}
	if p.UserID != userID {
		return Confirmation{}, ErrNotFound
	}

	if p.ConfirmedAt == nil {
		stored, err := s.storage.Exists(ctx, p.StorageKey)
		if err != nil {
			return Confirmation{}, err
		}
		if !stored {
			return Confirmation{}, ErrNotUploaded
		}
		if p, err = s.repo.MarkConfirmed(ctx, id, s.now()); err != nil {
			return Confirmation{}, err
		}
	}

	result, err := s.identify(ctx, p)
	if err != nil {
		log.Warn("species identification unavailable", "photo_id", p.ID, "err", err)
	}
	return Confirmation{Photo: p, Identification: result}, nil
}

// identify sends the photo file to the Identifier, if any.
// shortcut: no trail id yet (the app does not send it), so the AI uses its default list; pass the hike's trail once TRA-60 records it.
func (s *Service) identify(ctx context.Context, p Photo) (*Identification, error) {
	if s.identifier == nil {
		return nil, nil
	}
	file, err := s.storage.Open(ctx, p.StorageKey)
	if err != nil {
		return nil, fmt.Errorf("open photo file: %w", err)
	}
	defer file.Close()

	result, err := s.identifier.Identify(ctx, file, "")
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// storageKey groups the files by user, which keeps a per-user cleanup simple.
func storageKey(userID, id string) string {
	return "photos/" + userID + "/" + id
}
