package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/tkareine/enron-email-analyzer/internal/database"
	"github.com/tkareine/enron-email-analyzer/internal/domain"
)

type getTopSendersResponse struct {
	AnalysisID string      `json:"analysis_id"`
	Filename   string      `json:"filename"`
	Senders    []topSender `json:"senders"`
}

type topSender struct {
	Sender       string `json:"sender"`
	MessageCount int64  `json:"message_count"`
}

type errorAnalysisNotCompletedResponse struct {
	Error         string `json:"error"`
	AnalysisState string `json:"analysis_state"`
}

func (h *handler) getTopSendersEndpoint(w http.ResponseWriter, r *http.Request) {
	query, err := parseAnalysisQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var analysis domain.Analysis
	notFound := "no completed analysis"
	if query.AnalysisID != nil {
		notFound = "no such analysis"
		analysis, err = h.cfg.Database.FindOneAnalysis(r.Context(), *query.AnalysisID)
	} else {
		analysis, err = h.cfg.Database.FindLatestCompletedAnalysis(r.Context())
	}
	if errors.Is(err, database.ErrAnalysisNotFound) {
		writeError(w, http.StatusNotFound, notFound)
		return
	}
	if err != nil {
		slog.Error("GET /top-senders", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	if analysis.AnalysisState != domain.AnalysisStateCompleted {
		writeJSON(w, http.StatusConflict, errorAnalysisNotCompletedResponse{
			Error:         "analysis is not completed",
			AnalysisState: analysis.AnalysisState,
		})
		return
	}

	// The senders of a completed analysis don't change, so reading them
	// separately from the analysis is safe.
	senders, err := h.cfg.Database.FindTopSenders(r.Context(), analysis.ID, query.Count)
	if err != nil {
		slog.Error("GET /top-senders", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	writeJSON(w, http.StatusOK, makeGetTopSendersResponse(analysis, senders))
}

func makeGetTopSendersResponse(analysis domain.Analysis, senders []domain.AnalysisSender) getTopSendersResponse {
	resp := getTopSendersResponse{
		AnalysisID: analysis.ID.String(),
		Filename:   analysis.Filename,
		Senders:    make([]topSender, len(senders)),
	}
	for i, s := range senders {
		resp.Senders[i] = topSender{Sender: s.Sender, MessageCount: s.MessageCount}
	}
	return resp
}
