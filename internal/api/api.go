// Package api implements the HTTP handlers of the Analyzer API.
package api

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strings"

	"github.com/tkareine/enron-email-analyzer/internal/database"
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

type startRequest struct {
	Filename *string `json:"filename"`
}

type startResponse struct {
	ID            string `json:"id"`
	Filename      string `json:"filename"`
	AnalysisState string `json:"analysis_state"`
}

func (h *handler) postStartEndpoint(w http.ResponseWriter, r *http.Request) {
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		writeError(w, http.StatusBadRequest, "Content-Type must be application/json")
		return
	}

	var req startRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "request body must be a JSON object")
		return
	}
	// Decode reads only the next JSON value, so check that nothing follows it.
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "request body must be a single JSON object")
		return
	}
	if req.Filename == nil {
		writeError(w, http.StatusBadRequest, "filename is required")
		return
	}
	filename := *req.Filename
	if !isPlainFilename(filename) {
		writeError(w, http.StatusBadRequest, "filename must be a plain filename")
		return
	}

	archive, status, msg := h.openArchive(filename)
	if archive == nil {
		writeError(w, status, msg)
		return
	}

	release, ok := h.cfg.JobRunner.TryReserve()
	if !ok {
		_ = archive.Close()
		writeError(w, http.StatusServiceUnavailable, "too many analysis jobs")
		return
	}

	analysis, err := h.cfg.Database.InsertAnalysis(r.Context(), filename)
	if err != nil {
		release()
		_ = archive.Close()
		slog.Error("POST /start", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	h.cfg.JobRunner.StartAnalysis(release, analysis.ID, archive)

	w.Header().Set("Location", "/status?analysis_id="+analysis.ID)
	writeJSON(w, http.StatusAccepted, startResponse{
		ID:            analysis.ID,
		Filename:      analysis.Filename,
		AnalysisState: analysis.AnalysisState,
	})
}

// getStatusEndpoint is a stub.
func (h *handler) getStatusEndpoint(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotImplemented, "not implemented")
}

// isPlainFilename reports whether name names a file directly inside a
// directory.
func isPlainFilename(name string) bool {
	return name != "" && name != "." && name != ".." &&
		!strings.ContainsRune(name, '/') && !strings.ContainsRune(name, os.PathSeparator)
}

// openArchive opens filename inside the archive directory and checks that
// it's a gzip tar archive. On success, it returns the file positioned at
// its postStartEndpoint. Otherwise, it returns a nil file, and the response getStatusEndpoint and
// error message.
func (h *handler) openArchive(filename string) (*os.File, int, string) {
	root, err := os.OpenRoot(h.cfg.ArchiveDir)
	if err != nil {
		slog.Error("open archive dir", "error", err)
		return nil, http.StatusInternalServerError, "internal error"
	}
	defer root.Close()

	const notFound = "no such archive file"

	// Stat before opening, so that opening a FIFO doesn't block. Root
	// rejects absolute symlinks and symlinks pointing outside it.
	info, err := root.Stat(filename)
	if err != nil || !info.Mode().IsRegular() {
		return nil, http.StatusNotFound, notFound
	}
	f, err := root.Open(filename)
	if err != nil {
		return nil, http.StatusNotFound, notFound
	}

	if !isGzipTar(f) {
		_ = f.Close()
		return nil, http.StatusUnprocessableEntity, "file is not a gzip tar archive"
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		slog.Error("seek archive", "error", err)
		return nil, http.StatusInternalServerError, "internal error"
	}
	return f, 0, ""
}

// isGzipTar reports whether r starts with a gzip header followed by a
// tar header.
func isGzipTar(r io.Reader) bool {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return false
	}
	_, err = tar.NewReader(gz).Next()
	return err == nil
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
