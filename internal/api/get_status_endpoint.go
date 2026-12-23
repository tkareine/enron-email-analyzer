package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/tkareine/enron-email-analyzer/internal/database"
	"github.com/tkareine/enron-email-analyzer/internal/domain"
)

const (
	defaultCount = 10
	maxCount     = 100
)

type getStatusRequest struct {
	// AnalysisID is nil if the request doesn't select a single analysis.
	AnalysisID *domain.AnalysisID
	Count      int
}

type getStatusResponse struct {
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
	req, err := parseGetStatusRequest(r)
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

	writeJSON(w, http.StatusOK, makeGetStatusResponse(analyses))
}

// parseGetStatusRequest returns the query parameters in the request of GET
// /status. The message of the returned error is meant for the API client.
func parseGetStatusRequest(r *http.Request) (getStatusRequest, error) {
	// Unlike r.URL.Query, ParseQuery reports malformed parameters.
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return getStatusRequest{}, errors.New("malformed query string")
	}
	count, err := parseCount(query)
	if err != nil {
		return getStatusRequest{}, err
	}
	req := getStatusRequest{Count: count}
	if query.Has("analysis_id") {
		analysisID, err := domain.ParseAnalysisID(query.Get("analysis_id"))
		if err != nil {
			return getStatusRequest{}, errors.New("analysis_id must be a UUID")
		}
		req.AnalysisID = &analysisID
	}
	return req, nil
}

func makeGetStatusResponse(analyses []domain.Analysis) getStatusResponse {
	resp := getStatusResponse{Analyses: make([]statusAnalysis, len(analyses))}
	for i, a := range analyses {
		resp.Analyses[i] = makeStatusAnalysis(a)
	}
	return resp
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
