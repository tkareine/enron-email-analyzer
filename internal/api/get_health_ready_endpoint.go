package api

import (
	"log/slog"
	"net/http"
)

func (h *handler) getHealthReadyEndpoint(w http.ResponseWriter, r *http.Request) {
	if h.cfg.IsDatabaseMigrating() {
		writeError(w, http.StatusServiceUnavailable, "database migration is ongoing")
		return
	}
	if err := h.cfg.Database.Ping(r.Context()); err != nil {
		slog.Error("GET /health/ready", "error", err)
		writeError(w, http.StatusServiceUnavailable, "database is unavailable")
		return
	}

	writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}
