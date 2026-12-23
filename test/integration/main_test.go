// Package integration contains the integration test suites of the
// Analyzer API. See package support for their setup.
package integration

import (
	"os"
	"testing"

	"github.com/tkareine/enron-email-analyzer/test/support"
)

func TestMain(m *testing.M) {
	os.Exit(support.RunSuite(m))
}
