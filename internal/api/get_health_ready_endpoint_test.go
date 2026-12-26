package api_test

import (
	"net/http"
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
