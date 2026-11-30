//go:build integration

package photo_test

import (
	"bytes"
	"context"
	"errors"
	nethttp "net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/photo"
	"github.com/traily-org/server/internal/infrastructure/objectstore"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/testutil"
)

type retentionEnv struct {
	svc   *photo.Service
	store *objectstore.Store
	pool  *pgxpool.Pool
}

func newRetentionEnv(t *testing.T) (retentionEnv, string) {
	t.Helper()

	pool := testutil.NewPool(t)
	g := testutil.NewGarage(t)
	store := objectstore.New(objectstore.Config{
		Endpoint:       g.Endpoint,
		PublicEndpoint: g.Endpoint,
		Region:         g.Region,
		Bucket:         g.Bucket,
		AccessKey:      g.AccessKey,
		SecretKey:      g.SecretKey,
	})
	// The Garage container is shared by the test binary: start from an
	// empty photo prefix.
	err := store.WalkObjects(context.Background(), photo.KeyPrefix, func(objects []photo.StoredObject) error {
		for _, obj := range objects {
			if err := store.Delete(context.Background(), obj.Key); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("empty the bucket: %v", err)
	}

	return retentionEnv{
		svc:   photo.NewService(postgres.NewPhotoRepository(pool), store),
		store: store,
		pool:  pool,
	}, testutil.CreateUser(t, pool)
}

// upload requests a photo upload for userID and, when send is set, sends the
// file to the storage.
func (e retentionEnv) upload(t *testing.T, userID string, send bool) photo.Photo {
	t.Helper()

	body := []byte("photo bytes")
	p, u, err := e.svc.RequestUpload(context.Background(), photo.UploadRequest{
		UserID: userID, ContentType: photo.ContentTypeJPEG, SizeBytes: int64(len(body)),
	})
	if err != nil {
		t.Fatalf("RequestUpload() error = %v", err)
	}
	if !send {
		return p
	}

	req, err := nethttp.NewRequest(u.Method, u.URL, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("build upload: %v", err)
	}
	for name, value := range u.Headers {
		req.Header.Set(name, value)
	}
	resp, err := nethttp.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != nethttp.StatusOK {
		t.Fatalf("upload status = %d", resp.StatusCode)
	}
	return p
}

func (e retentionEnv) exists(t *testing.T, key string) bool {
	t.Helper()

	_, err := e.store.Stat(context.Background(), key)
	if errors.Is(err, photo.ErrObjectNotFound) {
		return false
	}
	if err != nil {
		t.Fatalf("Stat(%s) error = %v", key, err)
	}
	return true
}

func TestPurge_AppliesTheRetentionPolicy(t *testing.T) {
	env, userID := newRetentionEnv(t)
	ctx := context.Background()

	confirmed := env.upload(t, userID, true)
	if _, err := env.svc.Confirm(ctx, userID, confirmed.ID); err != nil {
		t.Fatalf("Confirm() error = %v", err)
	}
	uploadedNotConfirmed := env.upload(t, userID, true)
	neverUploaded := env.upload(t, userID, false)

	// A run now deletes nothing: the pending photos are younger than
	// PendingTTL.
	report, err := env.svc.Purge(ctx, time.Now())
	if err != nil || report != (photo.PurgeReport{}) {
		t.Fatalf("Purge(now) = %+v, %v, want nothing deleted", report, err)
	}

	// A run past PendingTTL and OrphanGrace deletes the pending photos only.
	report, err = env.svc.Purge(ctx, time.Now().Add(photo.PendingTTL+photo.OrphanGrace+time.Hour))
	if err != nil {
		t.Fatalf("Purge() error = %v", err)
	}
	if report.Pending != 2 || report.Orphans != 0 {
		t.Fatalf("Purge() = %+v, want 2 pending photos deleted", report)
	}

	for _, p := range []photo.Photo{uploadedNotConfirmed, neverUploaded} {
		if _, err := env.svc.Confirm(ctx, userID, p.ID); !errors.Is(err, photo.ErrNotFound) {
			t.Errorf("photo %s: Confirm() error = %v, want it deleted", p.ID, err)
		}
	}
	if env.exists(t, uploadedNotConfirmed.StorageKey) {
		t.Error("the file of the pending photo was kept")
	}
	if !env.exists(t, confirmed.StorageKey) {
		t.Error("the file of the confirmed photo was deleted")
	}
	if got, err := env.svc.Confirm(ctx, userID, confirmed.ID); err != nil || !got.Confirmed() {
		t.Errorf("confirmed photo = %+v, %v, want it kept", got, err)
	}
}

func TestPurge_DeletesTheFilesOfADeletedAccountAfterTheGracePeriod(t *testing.T) {
	env, userID := newRetentionEnv(t)
	ctx := context.Background()

	p := env.upload(t, userID, true)
	if _, err := env.svc.Confirm(ctx, userID, p.ID); err != nil {
		t.Fatalf("Confirm() error = %v", err)
	}
	if _, err := env.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	report, err := env.svc.Purge(ctx, time.Now())
	if err != nil || report.Orphans != 0 || !env.exists(t, p.StorageKey) {
		t.Fatalf("Purge(now) = %+v, %v, want the file kept during OrphanGrace", report, err)
	}

	report, err = env.svc.Purge(ctx, time.Now().Add(photo.OrphanGrace+time.Hour))
	if err != nil || report.Orphans != 1 {
		t.Fatalf("Purge() = %+v, %v, want the orphan file deleted", report, err)
	}
	if env.exists(t, p.StorageKey) {
		t.Fatal("the file of the deleted account was kept")
	}
}
