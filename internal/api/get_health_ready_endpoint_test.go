package api_test

import (
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/tkareine/enron-email-analyzer/internal/apitest"
)

func TestGetHealthReadyEndpointReturnsOKWhenDatabaseIsAvailable(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})

	resp := apitest.RequestGet(t, env, "/health/ready")

	apitest.RequireHealthResponseOK(t, resp)
}

func TestGetHealthReadyEndpointReturnsErrorUntilDatabaseIsAvailable(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	env.DenyDatabaseAppUser(t)

	resp := apitest.RequestGet(t, env, "/health/ready")

	apitest.RequireResponseError(t, resp, http.StatusServiceUnavailable)

	env.AllowDatabaseAppUser(t)

	resp = apitest.RequestGet(t, env, "/health/ready")

	apitest.RequireHealthResponseOK(t, resp)
}

func TestGetHealthReadyEndpointReturnsErrorUntilDatabaseIsMigrated(t *testing.T) {
	var migrating atomic.Bool
	migrating.Store(true)
	// The database is available, so that only the migration affects the
	// response.
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{IsDatabaseMigrating: migrating.Load})

	resp := apitest.RequestGet(t, env, "/health/ready")

	apitest.RequireResponseError(t, resp, http.StatusServiceUnavailable)

	migrating.Store(false)

	resp = apitest.RequestGet(t, env, "/health/ready")

	apitest.RequireHealthResponseOK(t, resp)
}
