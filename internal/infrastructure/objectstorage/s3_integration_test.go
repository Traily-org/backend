//go:build integration

package objectstorage_test

import (
	"bytes"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/traily-org/server/internal/infrastructure/objectstorage"
)

// GarageImage must stay aligned with docker-compose.yml.
const GarageImage = "dxflrs/garage:v2.5.0"

const (
	testBucket    = "traily-test"
	testAccessKey = "GK0123456789abcdef0123456789abcdef"
	testSecretKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

// startGarage runs a single-node Garage configured like docker-compose.yml.
func startGarage(t *testing.T) *objectstorage.S3 {
	t.Helper()
	ctx := context.Background()

	container, err := testcontainers.Run(ctx, GarageImage,
		testcontainers.WithCmd("/garage", "server", "--single-node", "--default-bucket"),
		testcontainers.WithEnv(map[string]string{
			"GARAGE_RPC_SECRET":         "aa00000000000000000000000000000000000000000000000000000000000000",
			"GARAGE_ADMIN_TOKEN":        "test-admin-token",
			"GARAGE_DEFAULT_ACCESS_KEY": testAccessKey,
			"GARAGE_DEFAULT_SECRET_KEY": testSecretKey,
			"GARAGE_DEFAULT_BUCKET":     testBucket,
		}),
		testcontainers.WithFiles(testcontainers.ContainerFile{
			HostFilePath:      "../../../garage.toml",
			ContainerFilePath: "/etc/garage.toml",
			FileMode:          0o644,
		}),
		testcontainers.WithExposedPorts("3900/tcp"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("3900/tcp").WithStartupTimeout(time.Minute)),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start garage: %v", err)
	}

	endpoint, err := container.PortEndpoint(ctx, "3900/tcp", "http")
	if err != nil {
		t.Fatalf("garage endpoint: %v", err)
	}
	return objectstorage.New(objectstorage.Config{
		Endpoint:        endpoint,
		Region:          "garage",
		Bucket:          testBucket,
		AccessKeyID:     testAccessKey,
		SecretAccessKey: testSecretKey,
	})
}

// put sends body to a presigned URL and returns the status code.
func put(t *testing.T, url string, body []byte) int {
	t.Helper()

	req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestS3_PresignedUpload_StoresFileOfAnnouncedSize(t *testing.T) {
	storage := startGarage(t)
	waitReady(t, storage)
	ctx := context.Background()
	key := "photos/user-1/photo-1"
	body := []byte("fake jpeg bytes")

	url, err := storage.PresignUpload(ctx, key, int64(len(body)), time.Minute)
	if err != nil {
		t.Fatalf("PresignUpload() error = %v", err)
	}
	if status := put(t, url, body); status != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200", status)
	}

	stored, err := storage.Exists(ctx, key)
	if err != nil || !stored {
		t.Errorf("Exists() = %v, %v; want true", stored, err)
	}
}

func TestS3_PresignedUpload_RejectsOtherSize(t *testing.T) {
	storage := startGarage(t)
	waitReady(t, storage)
	ctx := context.Background()
	key := "photos/user-1/photo-2"

	url, err := storage.PresignUpload(ctx, key, 4, time.Minute)
	if err != nil {
		t.Fatalf("PresignUpload() error = %v", err)
	}
	if status := put(t, url, []byte("much longer than four bytes")); status == http.StatusOK {
		t.Fatal("PUT of a larger file succeeded, want it refused")
	}

	stored, err := storage.Exists(ctx, key)
	if err != nil || stored {
		t.Errorf("Exists() = %v, %v; want false", stored, err)
	}
}

// waitReady retries a small upload until Garage has created its default
// bucket and key, which happens just after its port opens.
func waitReady(t *testing.T, storage *objectstorage.S3) {
	t.Helper()
	const attempts = 20
	for attempt := range attempts {
		url, err := storage.PresignUpload(context.Background(), "warmup", 2, time.Minute)
		if err != nil {
			t.Fatalf("PresignUpload() error = %v", err)
		}
		if put(t, url, []byte("ok")) == http.StatusOK {
			return
		}
		time.Sleep(time.Duration(attempt+1) * 100 * time.Millisecond)
	}
	t.Fatalf("garage not ready after %d attempts", attempts)
}
