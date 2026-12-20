// Package support sets up integration test suites of the Analyzer API.
// Each suite runs the API in-memory with net/http/httptest.Server
// against a dedicated Postgres server started with Testcontainers. The
// suites need Docker, and skip themselves when testing.Short() is true.
package support

import (
	"context"
	"flag"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"enron-email-analyzer/internal/api"
	"enron-email-analyzer/internal/database"
	"enron-email-analyzer/internal/job"
)

const (
	postgresImage = "postgres:19-alpine"
	databaseName  = "analyzerapidbtest"
	adminUser     = "analyzeradmin"
	adminPassword = "analyzeradmin"
	appUser       = "analyzerapp"
	appPassword   = "analyzerapp"
)

// Shared by the tests of a suite. The tests don't run in parallel,
// because they share the database.
var (
	adminPool *pgxpool.Pool // For test setup and assertions
	appPool   *pgxpool.Pool // For the Analyzer API
)

// RunSuite runs the tests of m, and returns the exit code for os.Exit.
// Unless testing.Short() is true, it first starts a Postgres server and
// migrates its database. Call it from TestMain.
func RunSuite(m *testing.M) int {
	flag.Parse()
	if testing.Short() {
		return m.Run()
	}
	return runWithPostgres(m)
}

func runWithPostgres(m *testing.M) int {
	ctx := context.Background()

	ctr, err := postgres.Run(ctx, postgresImage,
		postgres.WithDatabase(databaseName),
		postgres.WithUsername(adminUser),
		postgres.WithPassword(adminPassword),
		postgres.BasicWaitStrategies(),
	)
	defer func() {
		if err := testcontainers.TerminateContainer(ctr); err != nil {
			fmt.Fprintf(os.Stderr, "terminate postgres container: %v\n", err)
		}
	}()
	if err != nil {
		fmt.Fprintf(os.Stderr, "start postgres container: %v\n", err)
		return 1
	}

	adminURL, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		fmt.Fprintf(os.Stderr, "postgres connection string: %v\n", err)
		return 1
	}

	adminPool, err = pgxpool.New(ctx, adminURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect as %s: %v\n", adminUser, err)
		return 1
	}
	defer adminPool.Close()

	// The database user for the HTTP endpoint handlers exists before
	// migrations, as it would in a deployment.
	createAppUser := fmt.Sprintf("create role %s login password '%s'", appUser, appPassword)
	if _, err := adminPool.Exec(ctx, createAppUser); err != nil {
		fmt.Fprintf(os.Stderr, "create %s user: %v\n", appUser, err)
		return 1
	}

	if err := database.Migrate(ctx, adminURL); err != nil {
		fmt.Fprintf(os.Stderr, "database.Migrate: %v\n", err)
		return 1
	}

	appURL, err := url.Parse(adminURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse postgres connection string: %v\n", err)
		return 1
	}
	appURL.User = url.UserPassword(appUser, appPassword)
	appPool, err = pgxpool.New(ctx, appURL.String())
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect as %s: %v\n", appUser, err)
		return 1
	}
	defer appPool.Close()

	return m.Run()
}

// TestEnv is an Analyzer API running in-memory, with an empty database
// and an empty archive directory.
type TestEnv struct {
	Server     *httptest.Server
	ArchiveDir string
	Runner     *job.Runner
	// AdminPool connects as the analyzeradmin user, for test setup and
	// assertions.
	AdminPool *pgxpool.Pool
}

// TestEnvOptions configures a TestEnv. The zero value is valid.
type TestEnvOptions struct {
	// MaxNumJobs is ANALYZER_API_MAX_NUM_JOBS; zero means 4.
	MaxNumJobs int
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

	if _, err := adminPool.Exec(t.Context(), "truncate analysis cascade"); err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	// The application's context outlives the requests of a test.
	appCtx, cancelApp := context.WithCancel(context.Background())
	db := database.New(appPool)
	runner := job.NewRunner(appCtx, job.Config{Database: db, MaxNumJobs: opts.MaxNumJobs})
	archiveDir := t.TempDir()
	server := httptest.NewServer(api.NewHandler(api.Config{
		ArchiveDir: archiveDir,
		Database:   db,
		Runner:     runner,
	}))

	t.Cleanup(func() {
		server.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := runner.Shutdown(shutdownCtx); err != nil {
			t.Errorf("job.Runner.Shutdown: %v", err)
		}
		cancelApp()
	})

	return &TestEnv{Server: server, ArchiveDir: archiveDir, Runner: runner, AdminPool: adminPool}
}

// CountAnalyses returns the number of rows in the analysis table.
func (env *TestEnv) CountAnalyses(t *testing.T) int {
	t.Helper()
	var n int
	if err := env.AdminPool.QueryRow(t.Context(), "select count(*) from analysis").Scan(&n); err != nil {
		t.Fatalf("count analyses: %v", err)
	}
	return n
}
