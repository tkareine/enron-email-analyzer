package apitest

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"
	"uuid"

	"github.com/tkareine/enron-email-analyzer/internal/api"
	"github.com/tkareine/enron-email-analyzer/internal/database"
	"github.com/tkareine/enron-email-analyzer/internal/fixture"
	"github.com/tkareine/enron-email-analyzer/internal/job"

	"github.com/jackc/pgx/v5/pgxpool"
)

// clientTimeout limits each request made with TestEnv.Server.Client, so
// that a stuck HTTP handler fails the test quickly.
const clientTimeout = 10 * time.Second

// TestEnv is an Analyzer API running in-memory, with an empty database
// and an empty archive directory.
type TestEnv struct {
	Server     *httptest.Server
	ArchiveDir string
	Runner     *job.Runner
	// DatabaseAdminPool connects as the analyzeradmin user, for test setup and
	// assertions.
	DatabaseAdminPool *pgxpool.Pool
}

// TestEnvOptions configures a TestEnv. The zero value is valid.
type TestEnvOptions struct {
	// MaxNumJobs is ANALYZER_API_MAX_NUM_JOBS; zero means 4.
	MaxNumJobs int
	// HeartbeatInterval is job.Config.HeartbeatInterval; zero means its
	// default.
	HeartbeatInterval time.Duration
	// StaleAnalysisSweepInterval is job.Config.StaleAnalysisSweepInterval;
	// zero means its default. The sweeper runs only if the test calls
	// Runner.StartStaleAnalysisSweeper.
	StaleAnalysisSweepInterval time.Duration
	// IsDatabaseMigrating is api.Config.IsDatabaseMigrating; nil means that
	// the database is migrated already.
	IsDatabaseMigrating func() bool
}

// NewTestEnv returns a TestEnv, which stops when t finishes. Skips t if
// testing.Short() is true.
func NewTestEnv(t *testing.T, opts TestEnvOptions) *TestEnv {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}

	if opts.MaxNumJobs == 0 {
		opts.MaxNumJobs = 4
	}
	if opts.IsDatabaseMigrating == nil {
		opts.IsDatabaseMigrating = func() bool { return false }
	}

	if _, err := databaseAdminPool.Exec(t.Context(), "truncate analysis cascade"); err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	// The application's context outlives the requests of a test.
	appCtx, cancelApp := context.WithCancel(context.Background())
	db := database.New(databaseAppPool)
	jobRunner := job.NewRunner(appCtx, job.Config{
		Database:                   db,
		MaxNumJobs:                 opts.MaxNumJobs,
		HeartbeatInterval:          opts.HeartbeatInterval,
		StaleAnalysisSweepInterval: opts.StaleAnalysisSweepInterval,
	})
	archiveDir := t.TempDir()
	server := httptest.NewServer(api.NewHandler(api.Config{
		ArchiveDir:          archiveDir,
		Database:            db,
		JobRunner:           jobRunner,
		IsDatabaseMigrating: opts.IsDatabaseMigrating,
	}))
	server.Client().Timeout = clientTimeout

	t.Cleanup(func() {
		server.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := jobRunner.Shutdown(shutdownCtx); err != nil {
			t.Errorf("job.Runner.Shutdown: %v", err)
		}
		cancelApp()
	})

	return &TestEnv{Server: server, ArchiveDir: archiveDir, Runner: jobRunner, DatabaseAdminPool: databaseAdminPool}
}

// DenyDatabaseAppUser makes the database reject the connections of the
// Analyzer API, until the test calls AllowDatabaseAppUser or finishes.
// DatabaseAdminPool keeps working.
func (env *TestEnv) DenyDatabaseAppUser(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { env.setDatabaseAppUserLogin(t, "login") })
	env.setDatabaseAppUserLogin(t, "nologin")
}

// AllowDatabaseAppUser reverts DenyDatabaseAppUser.
func (env *TestEnv) AllowDatabaseAppUser(t *testing.T) {
	t.Helper()
	env.setDatabaseAppUserLogin(t, "login")
}

func (env *TestEnv) setDatabaseAppUserLogin(t *testing.T, option string) {
	t.Helper()
	// Not t.Context, which is canceled before the cleanup functions run.
	_, err := env.DatabaseAdminPool.Exec(context.Background(), "alter role "+databaseAppUser+" "+option)
	if err != nil {
		t.Fatalf("alter role %s %s: %v", databaseAppUser, option, err)
	}
	// The option affects only new connections, so close the current ones.
	databaseAppPool.Reset()
}

// CountAnalyses returns the number of rows in the analysis table.
func (env *TestEnv) CountAnalyses(t *testing.T) int {
	t.Helper()
	var n int
	if err := env.DatabaseAdminPool.QueryRow(t.Context(), "select count(*) from analysis").Scan(&n); err != nil {
		t.Fatalf("count analyses: %v", err)
	}
	return n
}

// InsertAnalyses inserts analyses into the analysis table, in the given
// order.
func (env *TestEnv) InsertAnalyses(t *testing.T, analyses ...fixture.Analysis) {
	t.Helper()
	for _, a := range analyses {
		_, err := env.DatabaseAdminPool.Exec(t.Context(),
			`insert into analysis
			   (id, filename, analysis_state, messages_processed, messages_skipped, error, created_at, finished_at)
			 values ($1, $2, $3, $4, $5, $6, $7, $8)`,
			a.ID, a.Filename, a.AnalysisState, a.MessagesProcessed, a.MessagesSkipped, a.Error, a.CreatedAt, a.FinishedAt,
		)
		if err != nil {
			t.Fatalf("insert analysis %s: %v", a.ID, err)
		}
	}
}

// InsertAnalysisSenders inserts senders of the analysis analysisID into the
// analysis_sender table, in the given order.
func (env *TestEnv) InsertAnalysisSenders(t *testing.T, analysisID uuid.UUID, senders ...fixture.AnalysisSender) {
	t.Helper()
	for _, s := range senders {
		_, err := env.DatabaseAdminPool.Exec(t.Context(),
			"insert into analysis_sender (analysis_id, sender, message_count) values ($1, $2, $3)",
			analysisID, s.Sender, s.MessageCount,
		)
		if err != nil {
			t.Fatalf("insert sender %s of analysis %s: %v", s.Sender, analysisID, err)
		}
	}
}
