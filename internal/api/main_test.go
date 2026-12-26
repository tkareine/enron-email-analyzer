package api_test

import (
	"os"
	"testing"

	"github.com/tkareine/enron-email-analyzer/internal/apitest"
)

func TestMain(m *testing.M) {
	os.Exit(apitest.RunSuite(m))
}
