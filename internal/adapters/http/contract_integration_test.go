//go:build integration

package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	nethttp "net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"microcks.io/go-client"
	microcks "microcks.io/testcontainers-go"

	"github.com/traily-org/server/internal/adapters/http/middleware"
	"github.com/traily-org/server/internal/auth"
	"github.com/traily-org/server/internal/domain/ban"
	"github.com/traily-org/server/internal/domain/photo"
	"github.com/traily-org/server/internal/domain/report"
	"github.com/traily-org/server/internal/domain/species"
	"github.com/traily-org/server/internal/domain/trail"
	"github.com/traily-org/server/internal/domain/user"
	"github.com/traily-org/server/internal/infrastructure/objectstore"
	"github.com/traily-org/server/internal/infrastructure/postgres"
	"github.com/traily-org/server/internal/seed"
	"github.com/traily-org/server/internal/testutil"
)

// The contract test replays the named examples of openapi.yaml on the real
// API, with the seeded database, through Microcks' OPEN_API_SCHEMA runner:
// each answer must have the status and Content-Type of its example, and a
// body that matches the schema of the spec. The client mocks the API from
// these examples, so this is what makes the mock trustworthy.
// See README.md, "Test de contrat".

// microcksImage must stay aligned with the mock task of Taskfile.yml and the
// mock job of the CI.
const microcksImage = "quay.io/microcks/microcks-uber:1.16.0-native"

// contractExcluded are the operations the contract test cannot replay, with
// the reason. Their behaviour is covered by the flow integration tests.
var contractExcluded = map[string]string{
	"POST /auth/refresh":        "the examples carry made-up refresh tokens, which the real API refuses (auth_flow_integration_test.go)",
	"POST /photos/{id}/confirm": "the identified example needs a file in the storage and the identification service (photo_flow_integration_test.go)",
}

// contractLaterSteps are replayed after every other operation, in this
// order, because they change what the others rely on: bob gets banned then
// unbanned, and alice deletes her account.
var contractLaterSteps = [][]string{
	{"POST /moderation/users/{id}/ban"},
	{"GET /moderation/users/{id}/ban"},
	{"DELETE /moderation/users/{id}/ban"},
	{"DELETE /users/me"},
}

func TestContract_RealAPIAnswersTheExamplesOfTheSpec(t *testing.T) {
	ctx := context.Background()
	gin.SetMode(gin.TestMode)

	pool := testutil.NewPool(t)
	if err := seed.Run(ctx, pool); err != nil {
		t.Fatalf("seed: %v", err)
	}
	api := httptest.NewServer(newContractServer(t, pool).Handler())
	t.Cleanup(api.Close)

	aliceToken := login(t, api.URL, "alice@traily.dev")
	moderatorToken := login(t, api.URL, "moderator@traily.dev")

	port := api.Listener.Addr().(*net.TCPAddr).Port
	container, err := microcks.Run(ctx, microcksImage,
		microcks.WithMainArtifact("openapi.yaml"),
		microcks.WithHostAccessPorts([]int{port}),
	)
	if err != nil {
		t.Fatalf("start Microcks: %v", err)
	}
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })

	// Every authenticated route is called as alice, the moderation routes as
	// the moderator. These headers replace those of the examples.
	headers := client.OperationHeaders{"globals": {bearer(aliceToken)}}
	steps := append([][]string{contractFirstStep(t)}, contractLaterSteps...)
	for _, step := range steps {
		for _, op := range step {
			if strings.Contains(op, " /moderation/") {
				headers[op] = []client.HeaderDTO{bearer(moderatorToken)}
			}
		}
	}

	endpoint := fmt.Sprintf("http://host.testcontainers.internal:%d%s", port, apiPrefix)
	for _, step := range steps {
		runContractStep(ctx, t, container, endpoint, step, headers)
	}
}

// contractFirstStep returns every operation of the spec that is neither
// excluded nor replayed later, so that a new operation is tested without
// changing this file.
func contractFirstStep(t *testing.T) []string {
	t.Helper()

	var later []string
	for _, step := range contractLaterSteps {
		later = append(later, step...)
	}
	var first, all []string
	for _, o := range specOperations(t) {
		all = append(all, o.id)
		if _, excluded := contractExcluded[o.id]; !excluded && !slices.Contains(later, o.id) {
			first = append(first, o.id)
		}
	}
	for op := range contractExcluded {
		if !slices.Contains(all, op) {
			t.Errorf("contractExcluded names %s, which is not an operation of the spec", op)
		}
	}
	return first
}

// runContractStep replays the examples of ops and reports every example the
// API does not answer as the spec says.
func runContractStep(ctx context.Context, t *testing.T, container *microcks.MicrocksContainer, endpoint string, ops []string, headers client.OperationHeaders) {
	t.Helper()

	result, err := container.TestEndpoint(ctx, &client.TestRequest{
		ServiceId:          "Traily API:1.0.0",
		RunnerType:         client.TestRunnerTypeOPENAPISCHEMA,
		TestEndpoint:       endpoint,
		Timeout:            30000,
		FilteredOperations: &ops,
		OperationsHeaders:  &headers,
	})
	if err != nil {
		t.Fatalf("run the contract test of %v: %v", ops, err)
	}
	if result.InProgress {
		t.Fatalf("contract test of %v still running after its timeout", ops)
	}

	tested := map[string]bool{}
	replayed := 0
	for _, tc := range deref(result.TestCaseResults) {
		tested[tc.OperationName] = true
		steps := deref(tc.TestStepResults)
		replayed += len(steps)
		if len(steps) == 0 {
			t.Errorf("%s: no example was replayed", tc.OperationName)
		}
		for _, step := range steps {
			if !step.Success {
				t.Errorf("%s, example %q: %s", tc.OperationName, deref(step.RequestName), strings.TrimSpace(deref(step.Message)))
			}
		}
	}
	for _, op := range ops {
		if !tested[op] {
			t.Errorf("%s: not tested by Microcks, check the operation name", op)
		}
	}
	t.Logf("%d operations, %d examples replayed: %v", len(tested), replayed, ops)
	if !result.Success && !t.Failed() {
		t.Errorf("Microcks reports a failure for %v without a failed example", ops)
	}
}

// newContractServer wires the API as cmd/main.go does, without the rate
// limits, which the replay would hit, and with a storage that is never
// called: requesting an upload only signs a URL.
func newContractServer(t *testing.T, pool *pgxpool.Pool) *Server {
	t.Helper()

	users := user.NewService(postgres.NewUserRepository(pool))
	authService := auth.NewService(users, postgres.NewRefreshTokenRepository(pool), auth.Config{
		AccessSecret:  []byte(strings.Repeat("a", 32)),
		RefreshSecret: []byte(strings.Repeat("r", 32)),
		AccessTTL:     15 * time.Minute,
		RefreshTTL:    30 * 24 * time.Hour,
		Issuer:        "traily-contract-test",
	})
	users.SetSessionRevoker(authService)
	bans := ban.NewService(postgres.NewBanRepository(pool), users)
	bans.SetSessionRevoker(authService)
	authService.SetBanChecker(bans)

	store := objectstore.New(objectstore.Config{
		Endpoint:       "http://storage.invalid",
		PublicEndpoint: "http://storage.invalid",
		Region:         "garage",
		Bucket:         "traily",
		AccessKey:      "contract-test",
		SecretKey:      "contract-test",
	})

	srv, err := NewServer(Deps{
		Users:            NewUserHandler(users),
		Auth:             NewAuthHandler(authService),
		Moderation:       NewModerationHandler(bans),
		Reports:          NewReportHandler(report.NewService(postgres.NewReportRepository(pool))),
		Photos:           NewPhotoHandler(photo.NewService(postgres.NewPhotoRepository(pool), store)),
		Trails:           NewTrailHandler(trail.NewService(postgres.NewTrailRepository(pool))),
		Species:          NewSpeciesHandler(species.NewService(postgres.NewSpeciesRepository(pool))),
		Authenticate:     middleware.Authenticate(authService),
		RejectBanned:     middleware.RejectBanned(bans),
		RequireModerator: middleware.RequireRole(user.RoleModerator, user.RoleAdmin),
	})
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}
	return srv
}

func login(t *testing.T, baseURL, email string) string {
	t.Helper()

	body, _ := json.Marshal(map[string]string{"email": email, "password": seed.Password})
	resp, err := nethttp.Post(baseURL+apiPrefix+"/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("log in as %s: %v", email, err)
	}
	defer func() { _ = resp.Body.Close() }()

	var env struct {
		Data struct {
			Tokens struct {
				AccessToken string `json:"access_token"`
			} `json:"tokens"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil || resp.StatusCode != nethttp.StatusOK {
		t.Fatalf("log in as %s: status %d, %v", email, resp.StatusCode, err)
	}
	return env.Data.Tokens.AccessToken
}

func bearer(token string) client.HeaderDTO {
	return client.HeaderDTO{Name: "Authorization", Values: "Bearer " + token}
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
