//go:build integration

package migrations_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/testutil"
	"github.com/traily-org/server/migrations"
)

func countSQLFiles(t *testing.T) int {
	t.Helper()

	files, err := filepath.Glob("*.sql")
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	n := 0
	for _, f := range files {
		if !migrations.IsDown(f) {
			n++
		}
	}
	return n
}

func countAppliedMigrations(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()

	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	return n
}

func tableExists(t *testing.T, pool *pgxpool.Pool, name string) bool {
	t.Helper()

	var exists bool
	if err := pool.QueryRow(context.Background(), `SELECT to_regclass($1) IS NOT NULL`, "public."+name).Scan(&exists); err != nil {
		t.Fatalf("check table %s: %v", name, err)
	}
	return exists
}

func totalPoints(t *testing.T, pool *pgxpool.Pool, userID string) int {
	t.Helper()

	var total int
	if err := pool.QueryRow(context.Background(), `SELECT total_points FROM users WHERE id = $1`, userID).Scan(&total); err != nil {
		t.Fatalf("read total_points: %v", err)
	}
	return total
}

func TestRun_EmptyDatabase_AppliesAllMigrations(t *testing.T) {
	pool := testutil.NewEmptyDatabase(t)
	ctx := context.Background()

	if err := migrations.Run(ctx, pool); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if got, want := countAppliedMigrations(t, pool), countSQLFiles(t); got != want {
		t.Fatalf("applied migrations = %d, want %d", got, want)
	}

	for _, table := range []string{
		"users", "trail_sessions", "trails", "waypoints", "refresh_tokens",
		"species", "photos", "observations", "user_points", "badges",
		"user_badges", "teams", "team_members", "protected_zones", "reports",
		"moderation_logs", "user_bans", "banned_identifiers",
	} {
		if !tableExists(t, pool, table) {
			t.Errorf("table %s should exist", table)
		}
	}
	for _, table := range []string{
		"app_user", "track", "trace", "activity", "publication", "poi",
		"trace_poi", "activity_poi", "herbier", "plant_species", "herbier_entry",
	} {
		if tableExists(t, pool, table) {
			t.Errorf("table %s should have been removed or renamed", table)
		}
	}

	var referenced string
	err := pool.QueryRow(ctx, `
		SELECT confrelid::regclass::text
		FROM pg_constraint
		WHERE conname = 'trail_sessions_user_id_fkey'`).Scan(&referenced)
	if err != nil {
		t.Fatalf("read trail_sessions_user_id_fkey: %v", err)
	}
	if referenced != "users" {
		t.Fatalf("trail_sessions.user_id references %q, want %q", referenced, "users")
	}
}

func TestRun_AlreadyApplied_IsIdempotent(t *testing.T) {
	pool := testutil.NewEmptyDatabase(t)
	ctx := context.Background()

	if err := migrations.Run(ctx, pool); err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	before := countAppliedMigrations(t, pool)

	if err := migrations.Run(ctx, pool); err != nil {
		t.Fatalf("second Run() error = %v", err)
	}

	if after := countAppliedMigrations(t, pool); after != before {
		t.Fatalf("applied migrations after replay = %d, want %d", after, before)
	}
}

func TestUserPointsTrigger_InsertAndDelete_MaintainsTotalPoints(t *testing.T) {
	pool := testutil.NewPool(t)
	ctx := context.Background()
	userID := testutil.CreateUser(t, pool)

	var firstID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO user_points (user_id, points, reason) VALUES ($1, 10, 'trail_completed') RETURNING id::text`,
		userID,
	).Scan(&firstID); err != nil {
		t.Fatalf("insert first user_points: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO user_points (user_id, points, reason) VALUES ($1, 25, 'observation_validated')`,
		userID,
	); err != nil {
		t.Fatalf("insert second user_points: %v", err)
	}

	if got := totalPoints(t, pool, userID); got != 35 {
		t.Fatalf("total_points after inserts = %d, want 35", got)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM user_points WHERE id = $1`, firstID); err != nil {
		t.Fatalf("delete user_points: %v", err)
	}

	if got := totalPoints(t, pool, userID); got != 25 {
		t.Fatalf("total_points after delete = %d, want 25", got)
	}
}

func TestUserPointsTrigger_UserDeleted_CascadesWithoutError(t *testing.T) {
	pool := testutil.NewPool(t)
	ctx := context.Background()
	userID := testutil.CreateUser(t, pool)

	if _, err := pool.Exec(ctx,
		`INSERT INTO user_points (user_id, points, reason) VALUES ($1, 10, 'trail_completed')`,
		userID,
	); err != nil {
		t.Fatalf("insert user_points: %v", err)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	var remaining int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_points WHERE user_id = $1`, userID).Scan(&remaining); err != nil {
		t.Fatalf("count user_points: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("user_points remaining after user delete = %d, want 0", remaining)
	}
}

func TestUserPointsTrigger_Update_MovesPoints(t *testing.T) {
	pool := testutil.NewPool(t)
	ctx := context.Background()
	alice := testutil.CreateUser(t, pool)
	bob := testutil.CreateUser(t, pool)

	var id string
	if err := pool.QueryRow(ctx,
		`INSERT INTO user_points (user_id, points, reason) VALUES ($1, 10, 'trail_completed') RETURNING id::text`,
		alice,
	).Scan(&id); err != nil {
		t.Fatalf("insert user_points: %v", err)
	}

	if _, err := pool.Exec(ctx, `UPDATE user_points SET points = 7 WHERE id = $1`, id); err != nil {
		t.Fatalf("update points: %v", err)
	}
	if got := totalPoints(t, pool, alice); got != 7 {
		t.Fatalf("alice total_points after points update = %d, want 7", got)
	}

	if _, err := pool.Exec(ctx, `UPDATE user_points SET user_id = $2 WHERE id = $1`, id, bob); err != nil {
		t.Fatalf("update user_id: %v", err)
	}
	if got := totalPoints(t, pool, alice); got != 0 {
		t.Fatalf("alice total_points after move = %d, want 0", got)
	}
	if got := totalPoints(t, pool, bob); got != 7 {
		t.Fatalf("bob total_points after move = %d, want 7", got)
	}
}

func TestRun_LegacyAppUserData_MergesIntoUsers(t *testing.T) {
	pool := testutil.NewEmptyDatabase(t)
	ctx := context.Background()

	legacy, err := filepath.Glob("*.sql")
	if err != nil {
		t.Fatalf("glob legacy migrations: %v", err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}
	for _, name := range legacy {
		if name >= "015" {
			continue
		}
		content, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if _, err := pool.Exec(ctx, string(content)); err != nil {
			t.Fatalf("apply %s: %v", name, err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
			t.Fatalf("record %s: %v", name, err)
		}
	}

	const (
		newAppUser   = "00000000-0000-0000-0000-0000000000a1"
		dupAppUser   = "00000000-0000-0000-0000-0000000000a2"
		existingUser = "00000000-0000-0000-0000-0000000000b1"
		trackOfNew   = "00000000-0000-0000-0000-0000000000c1"
		trackOfDup   = "00000000-0000-0000-0000-0000000000c2"
		lineString   = `ST_GeomFromText('LINESTRING(0 0, 1 1)', 4326)`
		insertTrack  = `INSERT INTO track (id, user_id, route) VALUES ($1, $2, ` + lineString + `)`
	)
	seed := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users (id, email, password, name) VALUES ($1, 'carol@example.com', 'hash', 'Carol')`, []any{existingUser}},
		{`INSERT INTO app_user (id, username, email) VALUES ($1, 'alice', 'alice@example.com')`, []any{newAppUser}},
		{`INSERT INTO app_user (id, username, email) VALUES ($1, 'carol', 'Carol@example.com')`, []any{dupAppUser}},
		{insertTrack, []any{trackOfNew, newAppUser}},
		{insertTrack, []any{trackOfDup, dupAppUser}},
	}
	for _, s := range seed {
		if _, err := pool.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatalf("seed %q: %v", s.sql, err)
		}
	}

	if err := migrations.Run(ctx, pool); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	owners := map[string]string{trackOfNew: newAppUser, trackOfDup: existingUser}
	for trackID, want := range owners {
		var got string
		if err := pool.QueryRow(ctx, `SELECT user_id::text FROM trail_sessions WHERE id = $1`, trackID).Scan(&got); err != nil {
			t.Fatalf("read owner of %s: %v", trackID, err)
		}
		if got != want {
			t.Fatalf("owner of %s = %s, want %s", trackID, got, want)
		}
	}

	var username, password string
	if err := pool.QueryRow(ctx, `SELECT username, password FROM users WHERE id = $1`, newAppUser).Scan(&username, &password); err != nil {
		t.Fatalf("read merged user: %v", err)
	}
	if username != "alice" || password != "!" {
		t.Fatalf("merged user = (%q, %q), want (\"alice\", \"!\")", username, password)
	}
	if tableExists(t, pool, "app_user") {
		t.Fatal("app_user still exists after migrations")
	}
}

func TestRun_EmptyDatabase_CreatesSpeciesAndZoneDetails(t *testing.T) {
	pool := testutil.NewPool(t)

	columns := map[string][]string{
		"species":         {"family", "ethical_advice"},
		"protected_zones": {"category", "regulations"},
	}
	for table, names := range columns {
		for _, name := range names {
			var exists bool
			if err := pool.QueryRow(context.Background(),
				`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2)`,
				table, name,
			).Scan(&exists); err != nil {
				t.Fatalf("check column %s.%s: %v", table, name, err)
			}
			if !exists {
				t.Errorf("column %s.%s is missing", table, name)
			}
		}
	}
}

// applyBefore applies, in order, every migration whose name sorts before
// limit and records it as applied, like Run would.
func applyBefore(t *testing.T, pool *pgxpool.Pool, limit string) {
	t.Helper()
	ctx := context.Background()

	names, err := filepath.Glob("*.sql")
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}
	for _, name := range names {
		if name >= limit || migrations.IsDown(name) {
			continue
		}
		content, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if _, err := pool.Exec(ctx, string(content)); err != nil {
			t.Fatalf("apply %s: %v", name, err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
			t.Fatalf("record %s: %v", name, err)
		}
	}
}

func TestRun_EmailsDifferingByCase_FailsWithExplicitMessage(t *testing.T) {
	pool := testutil.NewEmptyDatabase(t)
	ctx := context.Background()
	applyBefore(t, pool, "027")

	if _, err := pool.Exec(ctx, `INSERT INTO users (email, password, name) VALUES ('Ann@example.com', 'h', 'Ann'), ('ann@example.com', 'h', 'Ann 2')`); err != nil {
		t.Fatalf("seed users: %v", err)
	}

	err := migrations.Run(ctx, pool)
	if err == nil || !strings.Contains(err.Error(), "merged first: ann@example.com") {
		t.Fatalf("Run() error = %v, want the duplicate email to be reported", err)
	}
}

func TestRun_MixedCaseEmail_IsLowercased(t *testing.T) {
	pool := testutil.NewEmptyDatabase(t)
	ctx := context.Background()
	applyBefore(t, pool, "027")

	if _, err := pool.Exec(ctx, `INSERT INTO users (email, password, name) VALUES (' Bob@Example.com', 'h', 'Bob')`); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := migrations.Run(ctx, pool); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	var email string
	if err := pool.QueryRow(ctx, `SELECT email FROM users`).Scan(&email); err != nil {
		t.Fatalf("read email: %v", err)
	}
	if email != "bob@example.com" {
		t.Fatalf("email = %q, want %q", email, "bob@example.com")
	}
}

func TestTeamMembers_UniqueUser_RejectsSecondTeam(t *testing.T) {
	pool := testutil.NewPool(t)
	ctx := context.Background()
	userID := testutil.CreateUser(t, pool)

	var teamA, teamB string
	if err := pool.QueryRow(ctx, `INSERT INTO teams (name) VALUES ('Team Alpha') RETURNING id::text`).Scan(&teamA); err != nil {
		t.Fatalf("insert team A: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO teams (name) VALUES ('Team Beta') RETURNING id::text`).Scan(&teamB); err != nil {
		t.Fatalf("insert team B: %v", err)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $2)`, teamA, userID); err != nil {
		t.Fatalf("join team A: %v", err)
	}

	_, err := pool.Exec(ctx, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $2)`, teamB, userID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		t.Fatalf("second team insert error = %v, want unique violation (23505)", err)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM team_members WHERE team_id = $1 AND user_id = $2`, teamA, userID); err != nil {
		t.Fatalf("leave team A: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $2)`, teamB, userID); err != nil {
		t.Fatalf("join team B after leaving team A: %v", err)
	}

	if tableExists(t, pool, "idx_team_members_user") {
		t.Error("redundant index idx_team_members_user should have been dropped")
	}
}

func TestRun_UserInMultipleTeams_FailsWithExplicitMessage(t *testing.T) {
	pool := testutil.NewEmptyDatabase(t)
	ctx := context.Background()
	applyBefore(t, pool, "031")

	userID := testutil.CreateUser(t, pool)
	var teamA, teamB string
	if err := pool.QueryRow(ctx, `INSERT INTO teams (name) VALUES ('Team One') RETURNING id::text`).Scan(&teamA); err != nil {
		t.Fatalf("insert team A: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO teams (name) VALUES ('Team Two') RETURNING id::text`).Scan(&teamB); err != nil {
		t.Fatalf("insert team B: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $3), ($2, $3)`, teamA, teamB, userID); err != nil {
		t.Fatalf("seed multi-team memberships: %v", err)
	}

	err := migrations.Run(ctx, pool)
	if err == nil || !strings.Contains(err.Error(), "users belonging to multiple teams must be resolved first: "+userID) {
		t.Fatalf("Run() error = %v, want duplicate user_id to be reported", err)
	}
}

func columnExists(t *testing.T, pool *pgxpool.Pool, table, column string) bool {
	t.Helper()

	var exists bool
	if err := pool.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2)`,
		table, column,
	).Scan(&exists); err != nil {
		t.Fatalf("check column %s.%s: %v", table, column, err)
	}
	return exists
}

// reversibleMigrations returns the migrations from FirstReversible on, most
// recent first: the order Down reverts them in.
func reversibleMigrations(t *testing.T) []string {
	t.Helper()

	names, err := filepath.Glob("*.sql")
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	var reversible []string
	for _, name := range names {
		if !migrations.IsDown(name) && name >= migrations.FirstReversible {
			reversible = append(reversible, name)
		}
	}
	slices.Sort(reversible)
	slices.Reverse(reversible)
	return reversible
}

func TestDown_RevertsTheReversibleMigrationsThenRunReappliesThem(t *testing.T) {
	pool := testutil.NewEmptyDatabase(t)
	ctx := context.Background()
	if err := migrations.Run(ctx, pool); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	applied := countAppliedMigrations(t, pool)
	reversible := reversibleMigrations(t)

	for i, want := range reversible {
		name, err := migrations.Down(ctx, pool)
		if err != nil {
			t.Fatalf("Down() #%d error = %v", i+1, err)
		}
		if name != want {
			t.Fatalf("Down() #%d reverted %q, want %q (most recent first)", i+1, name, want)
		}
	}
	if got := countAppliedMigrations(t, pool); got != applied-len(reversible) {
		t.Fatalf("applied migrations = %d, want %d", got, applied-len(reversible))
	}
	if columnExists(t, pool, "species", "genus") || columnExists(t, pool, "species", "gbif_taxon_key") {
		t.Fatal("the columns of 032 are still there after Down")
	}
	if !columnExists(t, pool, "species", "family") {
		t.Fatal("Down removed a column created by an earlier migration")
	}

	if err := migrations.Run(ctx, pool); err != nil {
		t.Fatalf("Run() after Down error = %v", err)
	}
	if got := countAppliedMigrations(t, pool); got != applied {
		t.Fatalf("applied migrations = %d, want %d", got, applied)
	}
	if !columnExists(t, pool, "species", "genus") {
		t.Fatal("Run did not reapply the reverted migrations")
	}
}

func TestDown_StopsAtAMigrationWithoutDownScript(t *testing.T) {
	pool := testutil.NewEmptyDatabase(t)
	ctx := context.Background()
	if err := migrations.Run(ctx, pool); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for range reversibleMigrations(t) {
		if _, err := migrations.Down(ctx, pool); err != nil {
			t.Fatalf("Down() error = %v", err)
		}
	}
	applied := countAppliedMigrations(t, pool)

	name, err := migrations.Down(ctx, pool)

	if !errors.Is(err, migrations.ErrIrreversible) || name != "031_team_members_unique_user.sql" {
		t.Fatalf("Down() = %q, %v, want 031 reported irreversible", name, err)
	}
	if got := countAppliedMigrations(t, pool); got != applied {
		t.Fatalf("applied migrations = %d, want %d: nothing must change", got, applied)
	}
}

func TestObservations_OnePerPhoto(t *testing.T) {
	pool := testutil.NewPool(t)
	ctx := context.Background()
	userID := testutil.CreateUser(t, pool)
	photoID := testutil.SeedPhoto(t, pool, userID)
	insert := `INSERT INTO observations (user_id, photo_id, location) VALUES ($1, $2, ST_SetSRID(ST_MakePoint(6, 45), 4326))`

	if _, err := pool.Exec(ctx, insert, userID, photoID); err != nil {
		t.Fatalf("first observation: %v", err)
	}
	_, err := pool.Exec(ctx, insert, userID, photoID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "uq_observations_photo" {
		t.Fatalf("second observation of the photo: error = %v, want uq_observations_photo", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO observations (user_id, location) VALUES ($1, ST_SetSRID(ST_MakePoint(6, 45), 4326))`, userID); err != nil {
		t.Fatalf("observations without photo must stay allowed: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO observations (user_id, location) VALUES ($1, ST_SetSRID(ST_MakePoint(6, 45), 4326))`, userID); err != nil {
		t.Fatalf("observations without photo must stay allowed: %v", err)
	}
}

func TestDown_EmptyDatabase_HasNothingToRevert(t *testing.T) {
	pool := testutil.NewEmptyDatabase(t)

	if _, err := migrations.Down(context.Background(), pool); !errors.Is(err, migrations.ErrNothingToRevert) {
		t.Fatalf("Down() error = %v, want %v", err, migrations.ErrNothingToRevert)
	}
}

func TestTrailSessionsRecording_KeepsExistingSessions(t *testing.T) {
	pool := testutil.NewEmptyDatabase(t)
	ctx := context.Background()
	const name = "035_trail_sessions_recording.sql"
	applyBefore(t, pool, name)
	userID := testutil.CreateUser(t, pool)
	insert := func(isPrivate bool) string {
		var id string
		if err := pool.QueryRow(ctx, `
			INSERT INTO trail_sessions (user_id, recorded_path, is_private)
			VALUES ($1, ST_GeomFromText('LINESTRING(6 45, 6.1 45.1)', 4326), $2)
			RETURNING id::text`, userID, isPrivate).Scan(&id); err != nil {
			t.Fatalf("insert session: %v", err)
		}
		return id
	}
	private, public := insert(true), insert(false)

	if err := migrations.Run(ctx, pool); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	for id, want := range map[string]string{private: "private", public: "public"} {
		var got string
		if err := pool.QueryRow(ctx, `SELECT visibility::text FROM trail_sessions WHERE id = $1 AND started_at IS NOT NULL`, id).Scan(&got); err != nil || got != want {
			t.Fatalf("visibility = %q, %v, want %q", got, err, want)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO trail_sessions (user_id, started_at) VALUES ($1, now())`, userID); err != nil {
		t.Fatalf("insert a session without a path: %v", err)
	}

	for reverted := ""; reverted != name; {
		var err error
		if reverted, err = migrations.Down(ctx, pool); err != nil {
			t.Fatalf("Down() error = %v", err)
		}
	}
	var privates, total int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE is_private), count(*) FROM trail_sessions`).Scan(&privates, &total); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if privates != 1 || total != 2 {
		t.Fatalf("after Down: %d private of %d, want 1 of 2 (the one without a path is dropped)", privates, total)
	}
}
