//go:build integration

package objectstore_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	nethttp "net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/traily-org/server/internal/domain/photo"
	"github.com/traily-org/server/internal/infrastructure/objectstore"
	"github.com/traily-org/server/internal/testutil"
)

func newStore(t *testing.T) *objectstore.Store {
	t.Helper()

	g := testutil.NewGarage(t)
	return objectstore.New(objectstore.Config{
		Endpoint:       g.Endpoint,
		PublicEndpoint: g.Endpoint,
		Region:         g.Region,
		Bucket:         g.Bucket,
		AccessKey:      g.AccessKey,
		SecretKey:      g.SecretKey,
	})
}

// put sends body to the presigned upload, with its headers overridden by
// override, and returns the response status.
func put(t *testing.T, u photo.Upload, body []byte, override map[string]string) int {
	t.Helper()

	req, err := nethttp.NewRequest(u.Method, u.URL, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("build upload request: %v", err)
	}
	for name, value := range u.Headers {
		req.Header.Set(name, value)
	}
	for name, value := range override {
		req.Header.Set(name, value)
	}
	req.ContentLength = int64(len(body))

	resp, err := nethttp.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func newKey() string {
	return "photos/test/" + uuid.NewString() + ".jpg"
}

func TestStore_PresignedUploadThenStat(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	key := newKey()
	body := []byte("not really a jpeg, but the store does not care")

	u, err := store.PresignUpload(ctx, key, photo.ContentTypeJPEG, int64(len(body)), time.Minute)
	if err != nil {
		t.Fatalf("PresignUpload() error = %v", err)
	}
	if u.Method != nethttp.MethodPut {
		t.Fatalf("method = %q, want PUT", u.Method)
	}
	if u.Headers["Content-Type"] != "image/jpeg" {
		t.Fatalf("headers = %v, want the signed Content-Type", u.Headers)
	}
	if _, ok := u.Headers["Host"]; ok {
		t.Fatal("Host must be left to the HTTP client")
	}

	if status := put(t, u, body, nil); status != nethttp.StatusOK {
		t.Fatalf("upload status = %d, want 200", status)
	}

	obj, err := store.Stat(ctx, key)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if obj.SizeBytes != int64(len(body)) || obj.ContentType != "image/jpeg" {
		t.Fatalf("Stat() = %+v, want %d bytes of image/jpeg", obj, len(body))
	}
	file, err := store.Open(ctx, key)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer file.Close()
	if got, _ := io.ReadAll(file); string(got) != string(body) {
		t.Fatalf("Open() content = %q, want the uploaded file", got)
	}
}

func TestStore_PresignedUploadRejectsAnotherRequest(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	body := []byte("twelve bytes")

	tests := []struct {
		name     string
		body     []byte
		override map[string]string
	}{
		{"another media type", body, map[string]string{"Content-Type": "text/html"}},
		{"a larger file", append(body, " and more"...), nil},
		{"a smaller file", body[:4], nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key := newKey()
			u, err := store.PresignUpload(ctx, key, photo.ContentTypeJPEG, int64(len(body)), time.Minute)
			if err != nil {
				t.Fatalf("PresignUpload() error = %v", err)
			}

			if status := put(t, u, tt.body, tt.override); status < 400 {
				t.Fatalf("upload status = %d, want a refusal", status)
			}
			if _, err := store.Stat(ctx, key); !errors.Is(err, photo.ErrObjectNotFound) {
				t.Fatalf("Stat() error = %v, want nothing stored", err)
			}
		})
	}
}

func TestStore_PresignedUploadExpires(t *testing.T) {
	store := newStore(t)
	body := []byte("late")

	u, err := store.PresignUpload(context.Background(), newKey(), photo.ContentTypeJPEG, int64(len(body)), time.Second)
	if err != nil {
		t.Fatalf("PresignUpload() error = %v", err)
	}
	time.Sleep(2 * time.Second)

	if status := put(t, u, body, nil); status < 400 {
		t.Fatalf("upload status = %d, want the expired URL refused", status)
	}
}

func TestStore_Stat_NotFound(t *testing.T) {
	store := newStore(t)

	if _, err := store.Stat(context.Background(), newKey()); !errors.Is(err, photo.ErrObjectNotFound) {
		t.Fatalf("Stat() error = %v, want %v", err, photo.ErrObjectNotFound)
	}
}

func TestStore_Open_NotFound(t *testing.T) {
	store := newStore(t)

	if _, err := store.Open(context.Background(), newKey()); !errors.Is(err, photo.ErrObjectNotFound) {
		t.Fatalf("Open() error = %v, want %v", err, photo.ErrObjectNotFound)
	}
}

func TestStore_PresignDownload_ReadsTheObject(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	key := newKey()
	body := []byte("a photo of the Semnoz")
	u, err := store.PresignUpload(ctx, key, photo.ContentTypeJPEG, int64(len(body)), time.Minute)
	if err != nil {
		t.Fatalf("PresignUpload() error = %v", err)
	}
	if status := put(t, u, body, nil); status != nethttp.StatusOK {
		t.Fatalf("upload status = %d", status)
	}

	url, expiresAt, err := store.PresignDownload(ctx, key, time.Minute)
	if err != nil {
		t.Fatalf("PresignDownload() error = %v", err)
	}
	if time.Until(expiresAt) <= 0 || time.Until(expiresAt) > time.Minute {
		t.Fatalf("expires at %v, want within a minute", expiresAt)
	}

	resp, err := nethttp.Get(url)
	if err != nil {
		t.Fatalf("GET presigned URL: %v", err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != nethttp.StatusOK || !bytes.Equal(got, body) {
		t.Fatalf("GET = %d %q, want the uploaded bytes", resp.StatusCode, got)
	}

	// Without the signature, the private bucket refuses.
	unsigned, err := nethttp.Get(strings.SplitN(url, "?", 2)[0])
	if err != nil {
		t.Fatalf("GET unsigned URL: %v", err)
	}
	unsigned.Body.Close()
	if unsigned.StatusCode < 400 {
		t.Fatalf("unsigned GET status = %d, want a refusal", unsigned.StatusCode)
	}
}
