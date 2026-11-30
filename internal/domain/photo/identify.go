package photo

import (
	"context"
	"fmt"
	"io"
)

// Identifier is the species identification service (IA repository).
type Identifier interface {
	// Identify names the plant in the photo, comparing it with the species
	// of trailID, or of a default list when trailID is empty.
	Identify(ctx context.Context, photo io.Reader, trailID string) (Identification, error)
}

// Identification is the answer of the species identification. Species is
// nil when the AI abstains: it never guesses, but Alternatives still holds
// its best proposals.
type Identification struct {
	Species       *string
	CommonName    *string
	Confidence    float64
	Abstained     bool
	AbstainReason *string
	Alternatives  []Alternative
}

// Alternative is one ranked candidate species.
type Alternative struct {
	Species    string
	CommonName *string
	Score      float64
}

// SetIdentifier registers the species identification. Without one, Identify
// returns nil.
func (s *Service) SetIdentifier(identifier Identifier) {
	s.identifier = identifier
}

// Confirmation is the result of ConfirmAndIdentify.
type Confirmation struct {
	Photo Photo
	// Identification is nil when this call did not confirm the photo (it
	// was already confirmed), when no identifier is set, or when the
	// identification failed (IdentifyErr).
	Identification *Identification
	// IdentifyErr is why the identification failed. The photo is confirmed
	// anyway: the identification is optional.
	IdentifyErr error
}

// ConfirmAndIdentify confirms the photo like Confirm, then identifies its
// species. Only the call that confirms the photo identifies it, even among
// concurrent calls: confirming again never calls the identifier, which is
// slow and costly.
func (s *Service) ConfirmAndIdentify(ctx context.Context, userID, id string) (Confirmation, error) {
	p, confirmed, err := s.confirm(ctx, userID, id)
	if err != nil {
		return Confirmation{}, err
	}
	if !confirmed {
		return Confirmation{Photo: p}, nil
	}

	identification, err := s.identify(ctx, p)
	return Confirmation{Photo: p, Identification: identification, IdentifyErr: err}, nil
}

// identify names the species of the confirmed photo p. It returns nil, nil
// when no identifier is set.
// shortcut: no trail id yet (the app does not send it), so the AI uses its default list; pass the hike's trail once TRA-60 records it.
func (s *Service) identify(ctx context.Context, p Photo) (*Identification, error) {
	if s.identifier == nil {
		return nil, nil
	}

	file, err := s.storage.Open(ctx, p.StorageKey)
	if err != nil {
		return nil, fmt.Errorf("open photo file: %w", err)
	}
	defer func() { _ = file.Close() }() // read-only: a close error loses nothing

	result, err := s.identifier.Identify(ctx, file, "")
	if err != nil {
		return nil, err
	}
	return &result, nil
}
