package api

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/tkareine/enron-email-analyzer/internal/database"
	"github.com/tkareine/enron-email-analyzer/internal/domain"
)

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
	query, err := parseAnalysisQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var analyses []domain.Analysis
	if query.AnalysisID != nil {
		var analysis domain.Analysis
		analysis, err = h.cfg.Database.FindOneAnalysis(r.Context(), *query.AnalysisID)
		analyses = []domain.Analysis{analysis}
	} else {
		analyses, err = h.cfg.Database.FindManyAnalyses(r.Context(), query.Count)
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

func makeGetStatusResponse(analyses []domain.Analysis) getStatusResponse {
	resp := getStatusResponse{Analyses: make([]statusAnalysis, len(analyses))}
	for i, a := range analyses {
		resp.Analyses[i] = makeStatusAnalysis(a)
	}
	return resp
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
