// Package api implements the HTTP handlers of the Analyzer API.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"uuid"

	"github.com/tkareine/enron-email-analyzer/internal/database"
	"github.com/tkareine/enron-email-analyzer/internal/domain"
	"github.com/tkareine/enron-email-analyzer/internal/job"
)

// Config configures the HTTP handler.
type Config struct {
	// ArchiveDir is ANALYZER_API_ARCHIVE_DIR.
	ArchiveDir string
	Database   *database.Database
	JobRunner  *job.Runner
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
	return mux
}

const (
	defaultCount = 10
	maxCount     = 100
)

type statusRequest struct {
	// AnalysisID is nil if the request doesn't select a single analysis.
	AnalysisID *domain.AnalysisID
	Count      int
}

type statusResponse struct {
	Analyses []statusAnalysis `json:"analyses"`
}

type statusAnalysis struct {
	ID                string     `json:"id"`
	Filename          string     `json:"filename"`
	AnalysisState     string     `json:"analysis_state"`
	MessagesProcessed int64      `json:"messages_processed"`
	MessagesSkipped   int64      `json:"messages_skipped"`
	Error             *string    `json:"error"`
	CreatedAt         time.Time  `json:"created_at"`
	FinishedAt        *time.Time `json:"finished_at"`
}

func (h *handler) getStatusEndpoint(w http.ResponseWriter, r *http.Request) {
	req, err := parseStatusRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var analyses []domain.Analysis
	if req.AnalysisID != nil {
		var analysis domain.Analysis
		analysis, err = h.cfg.Database.FindOneAnalysis(r.Context(), *req.AnalysisID)
		analyses = []domain.Analysis{analysis}
	} else {
		analyses, err = h.cfg.Database.FindManyAnalyses(r.Context(), req.Count)
	}
	if errors.Is(err, database.ErrAnalysisNotFound) {
		writeError(w, http.StatusNotFound, "no such analysis")
		return
	}
	if err != nil {
		slog.Error("GET /status", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	resp := statusResponse{Analyses: make([]statusAnalysis, len(analyses))}
	for i, a := range analyses {
		resp.Analyses[i] = makeStatusAnalysis(a)
	}
	writeJSON(w, http.StatusOK, resp)
}

// parseStatusRequest returns the query parameters in the request of GET
// /status. The message of the returned error is meant for the API client.
func parseStatusRequest(r *http.Request) (statusRequest, error) {
	// Unlike r.URL.Query, ParseQuery reports malformed parameters.
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return statusRequest{}, errors.New("malformed query string")
	}
	count, err := parseCount(query)
	if err != nil {
		return statusRequest{}, err
	}
	req := statusRequest{Count: count}
	if query.Has("analysis_id") {
		id, err := uuid.Parse(query.Get("analysis_id"))
		if err != nil {
			return statusRequest{}, errors.New("analysis_id must be a UUID")
		}
		analysisID := domain.AnalysisID(id)
		req.AnalysisID = &analysisID
	}
	return req, nil
}

// parseCount returns the count query parameter, or its default value if
// it's missing.
func parseCount(query url.Values) (int, error) {
	if !query.Has("count") {
		return defaultCount, nil
	}
	count, err := strconv.Atoi(query.Get("count"))
	if err != nil || count < 1 || count > maxCount {
		return 0, fmt.Errorf("count must be an integer between 1 and %d", maxCount)
	}
	return count, nil
}

// makeStatusAnalysis returns the representation of a in the response of
// GET /status, with timestamps in the UTC timezone.
func makeStatusAnalysis(a domain.Analysis) statusAnalysis {
	s := statusAnalysis{
		ID:                a.ID.String(),
		Filename:          a.Filename,
		AnalysisState:     a.AnalysisState,
		MessagesProcessed: a.MessagesProcessed,
		MessagesSkipped:   a.MessagesSkipped,
		Error:             a.Error,
		CreatedAt:         a.CreatedAt.UTC(),
	}
	if a.FinishedAt != nil {
		finishedAt := a.FinishedAt.UTC()
		s.FinishedAt = &finishedAt
	}
	return s
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("write response", "error", err)
	}
}
