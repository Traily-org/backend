// Package seed fills a development database with sample accounts, content and
// reports, so that the moderation dashboard has something to show. Running it
// again is safe: rows that already exist are left alone.
//
// Every row has a fixed ID. The examples of openapi.yaml use the same IDs, so
// that they can be replayed on the real API (see README.md, "Exemples OpenAPI
// et Microcks").
package seed

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/traily-org/server/internal/domain/user"
)

// Password is the password of every seeded account. It is for local
// development only.
const Password = "traily-dev-password"

// IDs of the seeded rows. The first digit tells the table: 1 users, 2 trails,
// 3 photos, 4 species, 5 reports.
const (
	AdminID     = "10000000-0000-4000-8000-000000000001"
	ModeratorID = "10000000-0000-4000-8000-000000000002"
	AliceID     = "10000000-0000-4000-8000-000000000003"
	BobID       = "10000000-0000-4000-8000-000000000004"
	CharlieID   = "10000000-0000-4000-8000-000000000005"

	LakeLoopTrailID = "20000000-0000-4000-8000-000000000001"

	// AliceSummitPhotoID is a photo whose upload was requested but never
	// confirmed.
	AliceSummitPhotoID = "30000000-0000-4000-8000-000000000001"

	BellisID  = "40000000-0000-4000-8000-000000000001"
	ChamoisID = "40000000-0000-4000-8000-000000000002"

	PhotoReportID   = "50000000-0000-4000-8000-000000000001"
	BobReportID     = "50000000-0000-4000-8000-000000000002"
	TrailReportID   = "50000000-0000-4000-8000-000000000003"
	CharlieReportID = "50000000-0000-4000-8000-000000000004"
)

type account struct {
	id       string
	email    string
	username string
	name     string
	role     user.Role
}

var accounts = []account{
	{AdminID, "admin@traily.dev", "admin", "Admin Traily", user.RoleAdmin},
	{ModeratorID, "moderator@traily.dev", "moderator", "Modérateur Traily", user.RoleModerator},
	{AliceID, "alice@traily.dev", "alice", "Alice", user.RoleUser},
	{BobID, "bob@traily.dev", "bob", "Bob", user.RoleUser},
	{CharlieID, "charlie@traily.dev", "charlie", "Charlie", user.RoleUser},
}

type species struct {
	id, scientificName, commonName, category             string
	kingdom, phylum, className, orderName, family, genus string
	description, ethicalAdvice, protectionLevel, rarity  string
	observationMonths                                    []int16
	gbifTaxonKey                                         int64
	inpnCdNom                                            int32
}

var speciesList = []species{
	{
		id: BellisID, scientificName: "Bellis perennis", commonName: "Pâquerette vivace", category: "flora",
		kingdom: "Plantae", phylum: "Tracheophyta", className: "Magnoliopsida", orderName: "Asterales", family: "Asteraceae", genus: "Bellis",
		description:     "Petite fleur blanche à cœur jaune des pelouses et prairies.",
		ethicalAdvice:   "Ne pas cueillir dans les espaces protégés.",
		protectionLevel: "none", rarity: "common",
		observationMonths: []int16{2, 3, 4, 5, 6, 7, 8, 9, 10},
		gbifTaxonKey:      3117424, inpnCdNom: 85250,
	},
	{
		id: ChamoisID, scientificName: "Rupicapra rupicapra", commonName: "Chamois", category: "fauna",
		kingdom: "Animalia", phylum: "Chordata", className: "Mammalia", orderName: "Artiodactyla", family: "Bovidae", genus: "Rupicapra",
		description:     "Caprin des massifs montagneux, agile sur les pentes rocheuses.",
		ethicalAdvice:   "Observer à distance aux jumelles, sans s'approcher ni le poursuivre.",
		protectionLevel: "concern", rarity: "uncommon",
		observationMonths: []int16{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12},
		gbifTaxonKey:      2441118, inpnCdNom: 61119,
	},
}

type seededReport struct {
	id         string
	reporterID string
	targetType string
	targetID   string
	reason     string
	status     string
}

// reports are listed oldest first: each one is created a minute after the
// previous one, so that the dashboard, which lists newest first, shows them
// in a stable order.
var reports = []seededReport{
	{PhotoReportID, BobID, "photo", AliceSummitPhotoID, "Photo qui ne correspond pas à la randonnée, contenu choquant", "pending"},
	{BobReportID, CharlieID, "user", BobID, "Commentaires agressifs envers d'autres randonneurs", "pending"},
	{TrailReportID, AliceID, "trail", LakeLoopTrailID, "Le tracé traverse une zone protégée interdite au public", "pending"},
	{CharlieReportID, AliceID, "user", CharlieID, "Spam : publicités répétées dans ses contributions", "dismissed"},
}

const (
	// staleIDsQuery finds seeded accounts that exist with another ID than
	// theirs: the database was seeded before the IDs were fixed.
	staleIDsQuery = `
		SELECT u.email FROM users u
		JOIN unnest($1::text[], $2::uuid[]) AS s(email, id) ON lower(u.email) = s.email
		WHERE u.id <> s.id
		ORDER BY u.email`

	insertUserQuery = `
		INSERT INTO users (id, email, password, name, username, role)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT DO NOTHING`

	insertPhotoQuery = `
		INSERT INTO photos (id, user_id, storage_key)
		VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING`

	insertTrailQuery = `
		INSERT INTO trails (id, user_id, name, description, distance_meters, elevation_gain_meters, elevation_loss_meters, path)
		VALUES ($1, $2, $3, $4, 4200, 180, 180,
			ST_GeomFromText('LINESTRING(2.2945 48.8584, 2.2990 48.8600, 2.3010 48.8570)', 4326))
		ON CONFLICT DO NOTHING`

	insertSpeciesQuery = `
		INSERT INTO species (id, scientific_name, common_name, category,
			kingdom, phylum, class_name, order_name, family, genus,
			description, ethical_advice, protection_level, rarity, observation_months,
			gbif_taxon_key, inpn_cd_nom)
		VALUES ($1, $2, $3, $4::text::species_category,
			$5, $6, $7, $8, $9, $10,
			$11, $12, $13::text::protection_level, $14::text::rarity_level, $15,
			$16, $17)
		ON CONFLICT DO NOTHING`

	// insertReportQuery sets created_at $7 minutes in the past. A reviewed
	// report is reviewed by the moderator.
	insertReportQuery = `
		INSERT INTO reports (id, reporter_id, target_type, target_id, reason, status, reviewed_by, reviewed_at, created_at)
		VALUES ($1, $2, $3::text::report_target, $4, $5, $6::text::report_status,
			CASE WHEN $6 = 'pending' THEN NULL ELSE $8::uuid END,
			CASE WHEN $6 = 'pending' THEN NULL ELSE now() END,
			now() - make_interval(mins => $7))
		ON CONFLICT DO NOTHING`
)

// ErrSeededWithRandomIDs is returned when the database was seeded before the
// seeded rows had fixed IDs. The rows cannot be given their new IDs in place,
// because the foreign keys do not cascade updates: start from an empty
// database (see README.md, "Migrations").
var ErrSeededWithRandomIDs = errors.New("database seeded before the seed IDs were fixed: start from an empty database")

// Run inserts the sample data. It hashes the account passwords with the same
// cost as the API, so it takes a few seconds the first time.
func Run(ctx context.Context, pool *pgxpool.Pool) error {
	hash, err := user.HashPassword(Password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := checkIDs(ctx, tx); err != nil {
			return err
		}

		for _, a := range accounts {
			if _, err := tx.Exec(ctx, insertUserQuery, a.id, a.email, hash, a.name, a.username, string(a.role)); err != nil {
				return fmt.Errorf("seed user %s: %w", a.email, err)
			}
		}

		if _, err := tx.Exec(ctx, insertPhotoQuery, AliceSummitPhotoID, AliceID, "seed/alice-summit.jpg"); err != nil {
			return fmt.Errorf("seed photo: %w", err)
		}
		if _, err := tx.Exec(ctx, insertTrailQuery, LakeLoopTrailID, BobID, "Boucle du lac (seed)", "Parcours d'exemple pour le développement"); err != nil {
			return fmt.Errorf("seed trail: %w", err)
		}

		for _, s := range speciesList {
			if _, err := tx.Exec(ctx, insertSpeciesQuery, s.id, s.scientificName, s.commonName, s.category,
				s.kingdom, s.phylum, s.className, s.orderName, s.family, s.genus,
				s.description, s.ethicalAdvice, s.protectionLevel, s.rarity, s.observationMonths,
				s.gbifTaxonKey, s.inpnCdNom); err != nil {
				return fmt.Errorf("seed species %s: %w", s.scientificName, err)
			}
		}

		for i, r := range reports {
			minutesAgo := len(reports) - i
			if _, err := tx.Exec(ctx, insertReportQuery, r.id, r.reporterID, r.targetType, r.targetID, r.reason, r.status, minutesAgo, ModeratorID); err != nil {
				return fmt.Errorf("seed report %s: %w", r.id, err)
			}
		}
		return nil
	})
}

// checkIDs fails with ErrSeededWithRandomIDs if a seeded account exists with
// another ID than its own.
func checkIDs(ctx context.Context, tx pgx.Tx) error {
	emails := make([]string, len(accounts))
	ids := make([]string, len(accounts))
	for i, a := range accounts {
		emails[i], ids[i] = a.email, a.id
	}

	rows, err := tx.Query(ctx, staleIDsQuery, emails, ids)
	if err != nil {
		return fmt.Errorf("check seed IDs: %w", err)
	}
	stale, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("check seed IDs: %w", err)
	}
	if len(stale) > 0 {
		return fmt.Errorf("%w (accounts %v)", ErrSeededWithRandomIDs, stale)
	}
	return nil
}
