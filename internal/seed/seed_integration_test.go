//go:build integration

package seed_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/traily-org/server/internal/seed"
	"github.com/traily-org/server/internal/testutil"
)

func TestRun_IsIdempotentAndCreatesPendingReports(t *testing.T) {
	pool := testutil.NewPool(t)
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		if err := seed.Run(ctx, pool); err != nil {
			t.Fatalf("Run() #%d error = %v", i+1, err)
		}
	}

	counts := map[string]int{"users": 5, "photos": 1, "trails": 1, "species": 2, "reports": 4}
	for table, want := range counts {
		var got int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&got); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if got != want {
			t.Errorf("%s = %d after two runs, want %d", table, got, want)
		}
	}

	var pending, reviewedWithModerator int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status = 'pending'),
		       count(*) FILTER (WHERE status <> 'pending' AND reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL)
		FROM reports`).Scan(&pending, &reviewedWithModerator); err != nil {
		t.Fatalf("count reports: %v", err)
	}
	if pending != 3 || reviewedWithModerator != 1 {
		t.Errorf("pending = %d, handled with a moderator = %d, want 3 and 1", pending, reviewedWithModerator)
	}

	var role string
	if err := pool.QueryRow(ctx, `SELECT role FROM users WHERE email = 'moderator@traily.dev'`).Scan(&role); err != nil || role != "moderator" {
		t.Errorf("moderator role = %q, %v, want moderator", role, err)
	}
}

// The examples of openapi.yaml rely on these IDs.
func TestRun_UsesTheFixedIDs(t *testing.T) {
	pool := testutil.NewPool(t)
	ctx := context.Background()

	if err := seed.Run(ctx, pool); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	rows := []struct{ query, arg, want string }{
		{`SELECT id::text FROM users WHERE email = $1`, "alice@traily.dev", seed.AliceID},
		{`SELECT id::text FROM users WHERE email = $1`, "bob@traily.dev", seed.BobID},
		{`SELECT user_id::text FROM trails WHERE id = $1`, seed.LakeLoopTrailID, seed.BobID},
		{`SELECT user_id::text FROM photos WHERE id = $1`, seed.AliceSummitPhotoID, seed.AliceID},
		{`SELECT scientific_name FROM species WHERE id = $1`, seed.BellisID, "Bellis perennis"},
		{`SELECT target_id::text FROM reports WHERE id = $1`, seed.BobReportID, seed.BobID},
		{`SELECT reviewed_by::text FROM reports WHERE id = $1`, seed.CharlieReportID, seed.ModeratorID},
	}
	for _, r := range rows {
		var got string
		if err := pool.QueryRow(ctx, r.query, r.arg).Scan(&got); err != nil || got != r.want {
			t.Errorf("%s with %s = %q, %v, want %q", r.query, r.arg, got, err, r.want)
		}
	}

	var newestFirst []string
	got, err := pool.Query(ctx, `SELECT id::text FROM reports ORDER BY created_at DESC`)
	if err != nil {
		t.Fatalf("list reports: %v", err)
	}
	for got.Next() {
		var id string
		if err := got.Scan(&id); err != nil {
			t.Fatalf("scan report: %v", err)
		}
		newestFirst = append(newestFirst, id)
	}
	if err := got.Err(); err != nil {
		t.Fatalf("list reports: %v", err)
	}
	want := []string{seed.CharlieReportID, seed.TrailReportID, seed.BobReportID, seed.PhotoReportID}
	if !slices.Equal(newestFirst, want) {
		t.Errorf("reports newest first = %v, want %v", newestFirst, want)
	}
}

func TestRun_RefusesADatabaseSeededWithRandomIDs(t *testing.T) {
	pool := testutil.NewPool(t)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `
		INSERT INTO users (email, password, name, username, role)
		VALUES ('alice@traily.dev', 'x', 'Alice', 'alice', 'user')`); err != nil {
		t.Fatalf("insert old alice: %v", err)
	}

	if err := seed.Run(ctx, pool); !errors.Is(err, seed.ErrSeededWithRandomIDs) {
		t.Fatalf("Run() error = %v, want ErrSeededWithRandomIDs", err)
	}
}
