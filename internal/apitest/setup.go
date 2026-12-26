// Package apitest sets up integration test suites of the Analyzer API.
// Each suite runs the API in-memory with net/http/httptest.Server
// against a dedicated Postgres server started with Testcontainers. The
// suites need Docker, and skip themselves when testing.Short() is true.
package apitest

import (
	"context"
	"flag"
	"fmt"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/tkareine/enron-email-analyzer/internal/database"
)

const (
	postgresImage         = "postgres:19-alpine"
	databaseName          = "analyzerapidbtest"
	databaseAdminUser     = "analyzeradmin"
	databaseAdminPassword = "analyzeradmin"
	databaseAppUser       = "analyzerapp"
	databaseAppPassword   = "analyzerapp"
)

// Shared by the tests of a suite. The tests don't run in parallel,
// because they share the database.
var (
	databaseAdminPool *pgxpool.Pool // For test setup and assertions
	databaseAppPool   *pgxpool.Pool // For the Analyzer API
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
		postgres.WithUsername(databaseAdminUser),
		postgres.WithPassword(databaseAdminPassword),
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

	databaseAdminURL, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		fmt.Fprintf(os.Stderr, "postgres connection string: %v\n", err)
		return 1
	}

	databaseAdminPool, err = pgxpool.New(ctx, databaseAdminURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect as %s: %v\n", databaseAdminUser, err)
		return 1
	}
	defer databaseAdminPool.Close()

	// The database user for the HTTP endpoint handlers exists before
	// migrations, as it would in a deployment.
	createAppUser := fmt.Sprintf("create role %s login password '%s'", databaseAppUser, databaseAppPassword)
	if _, err := databaseAdminPool.Exec(ctx, createAppUser); err != nil {
		fmt.Fprintf(os.Stderr, "create %s user: %v\n", databaseAppUser, err)
		return 1
	}

	if err := database.Migrate(ctx, databaseAdminURL); err != nil {
		fmt.Fprintf(os.Stderr, "database.Migrate: %v\n", err)
		return 1
	}

	databaseAppURL, err := url.Parse(databaseAdminURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse postgres connection string: %v\n", err)
		return 1
	}
	databaseAppURL.User = url.UserPassword(databaseAppUser, databaseAppPassword)
	databaseAppPool, err = pgxpool.New(ctx, databaseAppURL.String())
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect as %s: %v\n", databaseAppUser, err)
		return 1
	}
	defer databaseAppPool.Close()

	return m.Run()
}
