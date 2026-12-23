// Package database implements Postgres queries and embedded migrations.
package database

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tkareine/enron-email-analyzer/internal/domain"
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

// analysisColumns selects the fields of domain.Analysis.
const analysisColumns = `id, filename, analysis_state::text, messages_processed,
	messages_skipped, error, created_at, finished_at`

// ErrAnalysisNotFound means that no analysis has the requested id.
var ErrAnalysisNotFound = errors.New("analysis not found")

// InsertAnalysis inserts a new analysis of filename in the INGESTING
// state.
func (db *Database) InsertAnalysis(ctx context.Context, filename string) (domain.Analysis, error) {
	// Query's error is also returned when collecting the rows.
	rows, _ := db.pool.Query(ctx,
		"insert into analysis (filename) values ($1) returning "+analysisColumns, filename)
	a, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[domain.Analysis])
	if err != nil {
		return domain.Analysis{}, fmt.Errorf("insert analysis: %w", err)
	}
	return a, nil
}

// FindOneAnalysis returns the analysis of id, or ErrAnalysisNotFound if it
// doesn't exist.
func (db *Database) FindOneAnalysis(ctx context.Context, id domain.AnalysisID) (domain.Analysis, error) {
	rows, _ := db.pool.Query(ctx,
		"select "+analysisColumns+" from analysis where id = $1", id)
	a, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[domain.Analysis])
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Analysis{}, ErrAnalysisNotFound
	}
	if err != nil {
		return domain.Analysis{}, fmt.Errorf("find one analysis: %w", err)
	}
	return a, nil
}

// FindManyAnalyses returns at most count analyses, newest first.
func (db *Database) FindManyAnalyses(ctx context.Context, count int) ([]domain.Analysis, error) {
	rows, _ := db.pool.Query(ctx,
		"select "+analysisColumns+" from analysis order by created_at desc, id limit $1", count)
	analyses, err := pgx.CollectRows(rows, pgx.RowToStructByName[domain.Analysis])
	if err != nil {
		return nil, fmt.Errorf("find many analyses: %w", err)
	}
	return analyses, nil
}

// Migrate applies the embedded database migrations that aren't applied
// yet, connecting with dbaAdminURL as the analyzeradmin user.
func Migrate(ctx context.Context, dbAdminURL string) error {
	conn, err := pgx.Connect(ctx, dbAdminURL)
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
