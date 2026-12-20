// Package api implements the HTTP handlers of the Analyzer API.
package api

import (
	"net/http"

	"enron-email-analyzer/internal/database"
	"enron-email-analyzer/internal/job"
)

// Config configures the HTTP handler.
type Config struct {
	// ArchiveDir is ANALYZER_API_ARCHIVE_DIR.
	ArchiveDir string
	Database   *database.Database
	Runner     *job.Runner
}

// NewHandler returns the HTTP handler of the Analyzer API.
func NewHandler(cfg Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"not implemented"}`, http.StatusNotImplemented)
	})
}
