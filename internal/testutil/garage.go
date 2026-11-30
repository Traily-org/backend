//go:build integration

package testutil

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	nethttp "net/http"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// GarageImage est l'image Docker du stockage objet ; elle doit rester alignée
// sur celle du docker-compose.
const GarageImage = "dxflrs/garage:v2.5.0"

// Identifiants du Garage de test. Garage impose le format des clés : GK suivi
// de 24 caractères hexadécimaux, et un secret de 64 caractères hexadécimaux.
const (
	garageBucket     = "traily-test"
	garageRegion     = "garage"
	garageAccessKey  = "GK0123456789abcdef01234567"
	garageSecretKey  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	garageAdminToken = "test-admin-token"
	garageRPCSecret  = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)

// garageConfig reprend docker/garage/garage.toml.
const garageConfig = `
metadata_dir = "/var/lib/garage/meta"
data_dir = "/var/lib/garage/data"
db_engine = "sqlite"
replication_factor = 1
rpc_bind_addr = "[::]:3901"
rpc_public_addr = "127.0.0.1:3901"

[s3_api]
s3_region = "garage"
api_bind_addr = "[::]:3900"

[admin]
api_bind_addr = "[::]:3903"
`

// Garage décrit le stockage objet de test : son URL S3, son bucket et la clé
// de l'API, qui n'a accès qu'à ce bucket.
type Garage struct {
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
}

var (
	garageOnce sync.Once
	garageErr  error
	garage     Garage
)

// NewGarage retourne le Garage de test, en démarrant au premier appel un
// container partagé par tout le binaire de test, configuré comme le fait
// docker/garage/init.sh.
func NewGarage(t *testing.T) Garage {
	t.Helper()

	garageOnce.Do(startGarage)
	if garageErr != nil {
		t.Fatalf("testutil: %v", garageErr)
	}
	return garage
}

func startGarage() {
	ctx := context.Background()

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        GarageImage,
			ExposedPorts: []string{"3900/tcp", "3903/tcp"},
			Env: map[string]string{
				"GARAGE_RPC_SECRET":  garageRPCSecret,
				"GARAGE_ADMIN_TOKEN": garageAdminToken,
			},
			Files: []testcontainers.ContainerFile{{
				Reader:            bytes.NewReader([]byte(garageConfig)),
				ContainerFilePath: "/etc/garage.toml",
				FileMode:          0o644,
			}},
			// L'image ne contient pas de shell : on attend une réponse HTTP de
			// l'API d'admin, quel que soit son statut (503 tant que le nœud n'a
			// pas de rôle).
			WaitingFor: wait.ForHTTP("/health").
				WithPort("3903/tcp").
				WithStatusCodeMatcher(func(int) bool { return true }).
				WithStartupTimeout(60 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		garageErr = fmt.Errorf("start garage container: %w", err)
		return
	}

	s3URL, err := container.PortEndpoint(ctx, "3900/tcp", "http")
	if err != nil {
		garageErr = fmt.Errorf("get garage s3 endpoint: %w", err)
		return
	}
	adminURL, err := container.PortEndpoint(ctx, "3903/tcp", "http")
	if err != nil {
		garageErr = fmt.Errorf("get garage admin endpoint: %w", err)
		return
	}

	if err := initGarage(ctx, adminURL); err != nil {
		garageErr = fmt.Errorf("init garage: %w", err)
		return
	}

	garage = Garage{
		Endpoint:  s3URL,
		Region:    garageRegion,
		Bucket:    garageBucket,
		AccessKey: garageAccessKey,
		SecretKey: garageSecretKey,
	}
}

// initGarage attribue un rôle au nœud, crée le bucket et importe la clé avec
// les droits de lecture et d'écriture sur ce seul bucket.
func initGarage(ctx context.Context, adminURL string) error {
	var status struct {
		Nodes []struct {
			ID string `json:"id"`
		} `json:"nodes"`
	}
	if err := garageAdmin(ctx, adminURL, nethttp.MethodGet, "GetClusterStatus", nil, &status); err != nil {
		return err
	}
	if len(status.Nodes) == 0 {
		return fmt.Errorf("no garage node")
	}

	roles := map[string]any{"roles": []map[string]any{{
		"id": status.Nodes[0].ID, "zone": "dc1", "capacity": 1_000_000_000, "tags": []string{},
	}}}
	if err := garageAdmin(ctx, adminURL, nethttp.MethodPost, "UpdateClusterLayout", roles, nil); err != nil {
		return err
	}
	if err := garageAdmin(ctx, adminURL, nethttp.MethodPost, "ApplyClusterLayout", map[string]int{"version": 1}, nil); err != nil {
		return err
	}

	var bucket struct {
		ID string `json:"id"`
	}
	if err := garageAdmin(ctx, adminURL, nethttp.MethodPost, "CreateBucket", map[string]string{"globalAlias": garageBucket}, &bucket); err != nil {
		return err
	}
	key := map[string]string{"accessKeyId": garageAccessKey, "secretAccessKey": garageSecretKey, "name": "traily-api"}
	if err := garageAdmin(ctx, adminURL, nethttp.MethodPost, "ImportKey", key, nil); err != nil {
		return err
	}
	allow := map[string]any{
		"bucketId":    bucket.ID,
		"accessKeyId": garageAccessKey,
		"permissions": map[string]bool{"read": true, "write": true, "owner": false},
	}
	return garageAdmin(ctx, adminURL, nethttp.MethodPost, "AllowBucketKey", allow, nil)
}

// garageAdmin appelle l'endpoint v2 de l'API d'admin, en décodant la réponse
// dans out quand il n'est pas nil.
func garageAdmin(ctx context.Context, adminURL, method, endpoint string, body, out any) error {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(payload)
	}

	req, err := nethttp.NewRequestWithContext(ctx, method, adminURL+"/v2/"+endpoint, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+garageAdminToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := nethttp.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s: status %d: %s", endpoint, resp.StatusCode, msg)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}
