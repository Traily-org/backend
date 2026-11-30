// Package migrations embarque les scripts SQL de ce dossier via go:embed et les
// applique sur la base, en ne rejouant que ceux qui ne l'ont pas encore été.
//
// Une migration NNN_nom.sql peut avoir un script d'annulation NNN_nom.down.sql,
// que Down exécute pour revenir en arrière. À partir de FirstReversible, chaque
// migration doit en avoir un.
package migrations

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// FirstReversible est le numéro de la première migration qui doit avoir un
// script d'annulation. Les migrations antérieures ne sont pas réversibles.
const FirstReversible = "032"

// downSuffix termine le nom des scripts d'annulation.
const downSuffix = ".down.sql"

// ErrNothingToRevert est renvoyée par Down quand aucune migration n'est
// appliquée.
var ErrNothingToRevert = errors.New("no migration to revert")

// ErrIrreversible est renvoyée par Down quand la dernière migration appliquée
// n'a pas de script d'annulation.
var ErrIrreversible = errors.New("migration has no down script")

//go:embed *.sql
var files embed.FS

const createTrackingTable = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version TEXT PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
);`

func Run(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, createTrackingTable); err != nil {
		return fmt.Errorf("create schema_migrations table: %w", err)
	}

	entries, err := files.ReadDir(".")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}

	var names []string
	for _, e := range entries {
		if !IsDown(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		applied, err := isApplied(ctx, pool, name)
		if err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if applied {
			continue
		}

		content, err := files.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", name, err)
		}

		if _, err := tx.Exec(ctx, string(content)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("apply migration %s: %w", name, err)
		}

		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("record migration %s: %w", name, err)
		}

		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}

	return nil
}

// Down annule la dernière migration appliquée en exécutant son script
// d'annulation, puis la retire de schema_migrations, dans une même
// transaction. Elle renvoie le nom de la migration annulée, ErrNothingToRevert
// si aucune n'est appliquée, ou ErrIrreversible si elle n'a pas de script
// d'annulation.
func Down(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	if _, err := pool.Exec(ctx, createTrackingTable); err != nil {
		return "", fmt.Errorf("create schema_migrations table: %w", err)
	}

	var name string
	err := pool.QueryRow(ctx, `SELECT version FROM schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNothingToRevert
	}
	if err != nil {
		return "", fmt.Errorf("find last migration: %w", err)
	}

	content, err := files.ReadFile(DownName(name))
	if err != nil {
		return name, fmt.Errorf("%s: %w", name, ErrIrreversible)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return name, fmt.Errorf("begin revert of %s: %w", name, err)
	}
	if _, err := tx.Exec(ctx, string(content)); err != nil {
		_ = tx.Rollback(ctx)
		return name, fmt.Errorf("revert migration %s: %w", name, err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM schema_migrations WHERE version = $1`, name); err != nil {
		_ = tx.Rollback(ctx)
		return name, fmt.Errorf("unrecord migration %s: %w", name, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return name, fmt.Errorf("commit revert of %s: %w", name, err)
	}
	return name, nil
}

// IsDown indique si name est un script d'annulation.
func IsDown(name string) bool {
	return strings.HasSuffix(name, downSuffix)
}

// DownName renvoie le nom du script d'annulation de la migration name.
func DownName(name string) string {
	return strings.TrimSuffix(name, ".sql") + downSuffix
}

func isApplied(ctx context.Context, pool *pgxpool.Pool, version string) (bool, error) {
	var exists bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, version).Scan(&exists)
	return exists, err
}
