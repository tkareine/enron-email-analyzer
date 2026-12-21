// Package database implements Postgres queries and embedded migrations.
package database

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrationLockID serializes migrations of concurrent API processes.
const migrationLockID = 7_311_209_431

// Database runs the queries of the Analyzer API.
type Database struct {
	pool *pgxpool.Pool
}

// New returns a Database using pool, connected as the analyzerapp user.
func New(pool *pgxpool.Pool) *Database {
	return &Database{pool: pool}
}

// Analysis is a row of the analysis table.
type Analysis struct {
	ID            string
	Filename      string
	AnalysisState string
}

// InsertAnalysis inserts a new analysis of filename in the INGESTING
// state.
func (db *Database) InsertAnalysis(ctx context.Context, filename string) (Analysis, error) {
	var a Analysis
	err := db.pool.QueryRow(ctx,
		"insert into analysis (filename) values ($1) returning id::text, filename, analysis_state::text",
		filename,
	).Scan(&a.ID, &a.Filename, &a.AnalysisState)
	if err != nil {
		return Analysis{}, fmt.Errorf("insert analysis: %w", err)
	}
	return a, nil
}

// Migrate applies the embedded database migrations that aren't applied
// yet, connecting with adminURL as the analyzeradmin user.
func Migrate(ctx context.Context, adminURL string) error {
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)

	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock($1)", migrationLockID); err != nil {
			return fmt.Errorf("lock migrations: %w", err)
		}
		if _, err := tx.Exec(ctx, "create table if not exists schema_migration (name text primary key)"); err != nil {
			return fmt.Errorf("create schema_migration table: %w", err)
		}
		for _, name := range names {
			tag, err := tx.Exec(ctx, "insert into schema_migration (name) values ($1) on conflict do nothing", name)
			if err != nil {
				return fmt.Errorf("record migration %s: %w", name, err)
			}
			if tag.RowsAffected() == 0 {
				continue // Applied already
			}
			sql, err := migrations.ReadFile(name)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("apply migration %s: %w", name, err)
			}
		}
		return nil
	})
}
