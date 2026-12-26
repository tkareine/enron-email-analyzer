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

// Ping checks that the database accepts queries.
func (db *Database) Ping(ctx context.Context) error {
	if err := db.pool.Ping(ctx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}
	return nil
}

// analysisColumns selects the fields of domain.Analysis.
const analysisColumns = `id, filename, analysis_state::text, messages_processed,
	messages_skipped, error, created_at, finished_at`

// ErrAnalysisNotFound means that no analysis matches the query.
var ErrAnalysisNotFound = errors.New("analysis not found")

// InsertAnalysis inserts a new analysis of filename in the ANALYZING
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

// ErrAnalysisNotAnalyzing means that the analysis to update isn't in the
// ANALYZING state.
var ErrAnalysisNotAnalyzing = errors.New("analysis is not analyzing")

// UpdateAnalysisProgress updates the message counts and the heartbeat of the
// analysis of id. It returns ErrAnalysisNotAnalyzing if the analysis isn't
// in the ANALYZING state.
func (db *Database) UpdateAnalysisProgress(ctx context.Context, id domain.AnalysisID, messagesProcessed, messagesSkipped int64) error {
	tag, err := db.pool.Exec(ctx,
		`update analysis
		 set messages_processed = $2, messages_skipped = $3, heartbeat_at = now()
		 where id = $1 and analysis_state = $4`,
		id, messagesProcessed, messagesSkipped, domain.AnalysisStateAnalyzing)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrAnalysisNotAnalyzing
	}
	if err != nil {
		return fmt.Errorf("update analysis progress: %w", err)
	}
	return nil
}

// CompleteAnalysis stores the result of the analysis of id, and changes its
// state from ANALYZING to COMPLETED, in one transaction.
func (db *Database) CompleteAnalysis(ctx context.Context, id domain.AnalysisID, result domain.AnalysisResult) error {
	senders := make([][]any, 0, len(result.CountsBySender))
	for sender, count := range result.CountsBySender {
		senders = append(senders, []any{id, sender, count})
	}

	err := pgx.BeginFunc(ctx, db.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`update analysis
			 set analysis_state = $2, messages_processed = $3, messages_skipped = $4, finished_at = now()
			 where id = $1 and analysis_state = $5`,
			id, domain.AnalysisStateCompleted, result.MessagesProcessed, result.MessagesSkipped, domain.AnalysisStateAnalyzing)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrAnalysisNotAnalyzing
		}
		_, err = tx.CopyFrom(ctx,
			pgx.Identifier{"analysis_sender"},
			[]string{"analysis_id", "sender", "message_count"},
			pgx.CopyFromRows(senders))
		return err
	})
	if err != nil {
		return fmt.Errorf("complete analysis: %w", err)
	}
	return nil
}

// FailAnalysis changes the state of the analysis of id from ANALYZING to
// FAILED, with message as its error.
func (db *Database) FailAnalysis(ctx context.Context, id domain.AnalysisID, message string) error {
	tag, err := db.pool.Exec(ctx,
		`update analysis
		 set analysis_state = $2, error = $3, finished_at = now()
		 where id = $1 and analysis_state = $4`,
		id, domain.AnalysisStateFailed, message, domain.AnalysisStateAnalyzing)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrAnalysisNotAnalyzing
	}
	if err != nil {
		return fmt.Errorf("fail analysis: %w", err)
	}
	return nil
}

// FailStaleAnalyses changes the state of the analyses that haven't had a
// heartbeat within 30 seconds from ANALYZING to FAILED, and returns their
// ids. It uses the database clock, so that clock skew between API processes
// doesn't matter.
func (db *Database) FailStaleAnalyses(ctx context.Context) ([]domain.AnalysisID, error) {
	rows, _ := db.pool.Query(ctx,
		`update analysis
		 set analysis_state = $1,
		     error          = 'analysis job stopped sending heartbeats',
		     finished_at    = now()
		 where analysis_state = $2
		   and heartbeat_at < now() - interval '30 seconds'
		 returning id`,
		domain.AnalysisStateFailed, domain.AnalysisStateAnalyzing)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[domain.AnalysisID])
	if err != nil {
		return nil, fmt.Errorf("fail stale analyses: %w", err)
	}
	return ids, nil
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

// FindLatestCompletedAnalysis returns the newest analysis in the COMPLETED
// state, or ErrAnalysisNotFound if there are none.
func (db *Database) FindLatestCompletedAnalysis(ctx context.Context) (domain.Analysis, error) {
	rows, _ := db.pool.Query(ctx,
		"select "+analysisColumns+` from analysis
		 where analysis_state = $1
		 order by created_at desc, id
		 limit 1`, domain.AnalysisStateCompleted)
	a, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[domain.Analysis])
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Analysis{}, ErrAnalysisNotFound
	}
	if err != nil {
		return domain.Analysis{}, fmt.Errorf("find latest completed analysis: %w", err)
	}
	return a, nil
}

// FindTopSenders returns at most count senders of the analysis of id, the
// sender with the most messages first.
func (db *Database) FindTopSenders(ctx context.Context, id domain.AnalysisID, count int) ([]domain.AnalysisSender, error) {
	rows, _ := db.pool.Query(ctx,
		`select sender, message_count from analysis_sender
		 where analysis_id = $1
		 order by message_count desc, sender
		 limit $2`, id, count)
	senders, err := pgx.CollectRows(rows, pgx.RowToStructByName[domain.AnalysisSender])
	if err != nil {
		return nil, fmt.Errorf("find top senders: %w", err)
	}
	return senders, nil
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
