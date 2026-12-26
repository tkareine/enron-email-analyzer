package api_test

import (
	"testing"

	"github.com/tkareine/enron-email-analyzer/internal/apitest"
)

func TestGetHealthLiveEndpointReturnsOK(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})

	resp := apitest.RequestGet(t, env, "/health/live")

	apitest.RequireHealthResponseOK(t, resp)
}

func TestGetHealthLiveEndpointReturnsOKWhenDatabaseIsUnavailable(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	env.DenyDatabaseAppUser(t)

	resp := apitest.RequestGet(t, env, "/health/live")

	apitest.RequireHealthResponseOK(t, resp)
}

func TestGetHealthLiveEndpointReturnsOKDuringDatabaseMigration(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{
		IsDatabaseMigrating: func() bool { return true },
	})

	resp := apitest.RequestGet(t, env, "/health/live")

	apitest.RequireHealthResponseOK(t, resp)
}
