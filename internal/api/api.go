// Package api implements the HTTP handlers of the Analyzer API.
package api

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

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

type startRequest struct {
	Filename *string `json:"filename"`
}

type startResponse struct {
	ID            string `json:"id"`
	Filename      string `json:"filename"`
	AnalysisState string `json:"analysis_state"`
}

func (h *handler) postStartEndpoint(w http.ResponseWriter, r *http.Request) {
	filename, err := parseStartRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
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

	w.Header().Set("Location", "/status?analysis_id="+analysis.ID.String())
	writeJSON(w, http.StatusAccepted, startResponse{
		ID:            analysis.ID.String(),
		Filename:      analysis.Filename,
		AnalysisState: analysis.AnalysisState,
	})
}

// parseStartRequest returns the filename in the request of POST /start. The
// message of the returned error is meant for the API client.
func parseStartRequest(r *http.Request) (string, error) {
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		return "", errors.New("Content-Type must be application/json")
	}

	var req startRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		return "", errors.New("request body must be a JSON object")
	}
	// Decode reads only the next JSON value, so check that nothing follows it.
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return "", errors.New("request body must be a single JSON object")
	}
	if req.Filename == nil {
		return "", errors.New("filename is required")
	}
	if !isPlainFilename(*req.Filename) {
		return "", errors.New("filename must be a plain filename")
	}
	return *req.Filename, nil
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
