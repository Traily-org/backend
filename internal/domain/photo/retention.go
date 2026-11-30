package photo

import (
	"context"
	"fmt"
	"time"
)

// Retention policy of photo files.
const (
	// PendingTTL is how long a photo can stay unconfirmed before it is
	// deleted. It is far longer than UploadTTL, so that no upload still in
	// progress is ever deleted.
	PendingTTL = 24 * time.Hour
	// OrphanGrace is how long an object without a photo row is kept. It
	// protects files written moments ago, such as files being restored from
	// a backup while the database is not restored yet.
	OrphanGrace = 24 * time.Hour
	// KeyPrefix is the prefix of every photo object, see StorageKey.
	KeyPrefix = "photos/"
	// purgeBatchSize is the number of pending photos deleted per query.
	purgeBatchSize = 100
)

// PurgeReport counts what a retention run deleted.
type PurgeReport struct {
	// Pending is the number of photos deleted because they were never
	// confirmed within PendingTTL.
	Pending int
	// Orphans is the number of objects deleted because no photo references
	// them for more than OrphanGrace, such as the files of a deleted account.
	Orphans int
}

// Purge applies the retention policy at now: it deletes the photos left
// unconfirmed for more than PendingTTL, with their file if it was uploaded,
// then the objects that no photo references and that were not modified for
// OrphanGrace. Confirmed photos are kept as long as their row exists:
// deleting an account deletes its photo rows, and their files are deleted
// once OrphanGrace has passed.
func (s *Service) Purge(ctx context.Context, now time.Time) (PurgeReport, error) {
	var report PurgeReport

	pending, err := s.purgePending(ctx, now.Add(-PendingTTL))
	report.Pending = pending
	if err != nil {
		return report, fmt.Errorf("purge pending photos: %w", err)
	}

	orphans, err := s.purgeOrphans(ctx, now.Add(-OrphanGrace))
	report.Orphans = orphans
	if err != nil {
		return report, fmt.Errorf("purge orphan objects: %w", err)
	}

	return report, nil
}

// purgePending deletes the photos never confirmed and created before cutoff.
// The file goes first: if deleting the row then fails, the next run finds
// the photo again.
func (s *Service) purgePending(ctx context.Context, cutoff time.Time) (int, error) {
	deleted := 0
	for {
		photos, err := s.repo.ListPendingBefore(ctx, cutoff, purgeBatchSize)
		if err != nil {
			return deleted, err
		}
		for _, p := range photos {
			if err := s.storage.Delete(ctx, p.StorageKey); err != nil {
				return deleted, err
			}
			if err := s.repo.Delete(ctx, p.ID); err != nil {
				return deleted, err
			}
			deleted++
		}
		if len(photos) < purgeBatchSize {
			return deleted, nil
		}
	}
}

// purgeOrphans deletes the photo objects that no photo row references and
// that were last modified before cutoff. A row is always created before its
// file can be uploaded, so an object without a row was left behind by a
// deleted photo.
func (s *Service) purgeOrphans(ctx context.Context, cutoff time.Time) (int, error) {
	deleted := 0
	err := s.storage.WalkObjects(ctx, KeyPrefix, func(objects []StoredObject) error {
		keys := make([]string, len(objects))
		for i, obj := range objects {
			keys[i] = obj.Key
		}
		existing, err := s.repo.ExistingKeys(ctx, keys)
		if err != nil {
			return err
		}
		for _, obj := range objects {
			if existing[obj.Key] || !obj.LastModified.Before(cutoff) {
				continue
			}
			if err := s.storage.Delete(ctx, obj.Key); err != nil {
				return err
			}
			deleted++
		}
		return nil
	})
	return deleted, err
}
