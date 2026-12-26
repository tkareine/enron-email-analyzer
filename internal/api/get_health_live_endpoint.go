package api

import "net/http"

func (h *handler) getHealthLiveEndpoint(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}
