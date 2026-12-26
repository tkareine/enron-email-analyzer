// Package api implements the HTTP handlers of the Analyzer API.
package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/tkareine/enron-email-analyzer/internal/database"
	"github.com/tkareine/enron-email-analyzer/internal/job"
)

// Config configures the HTTP handler.
type Config struct {
	// ArchiveDir is ANALYZER_API_ARCHIVE_DIR.
	ArchiveDir string
	Database   *database.Database
	JobRunner  *job.Runner
	// IsDatabaseMigrating reports whether the process is still migrating
	// the database. It's called concurrently.
	IsDatabaseMigrating func() bool
}

type handler struct {
	cfg Config
}

// NewHandler returns the HTTP handler of the Analyzer API.
func NewHandler(cfg Config) http.Handler {
	h := &handler{cfg: cfg}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /start", h.postStartEndpoint)
	mux.HandleFunc("GET /status", h.getStatusEndpoint)
	mux.HandleFunc("GET /top-senders", h.getTopSendersEndpoint)
	mux.HandleFunc("GET /health/live", h.getHealthLiveEndpoint)
	mux.HandleFunc("GET /health/ready", h.getHealthReadyEndpoint)
	return mux
}

type errorResponse struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorResponse{Error: msg})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("write response", "error", err)
	}
}
