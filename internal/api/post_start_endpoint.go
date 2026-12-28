package api

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strings"
)

// maxPostStartBodyBytes is the greatest size of the request body of POST
// /start. The body has only a filename, so this is plenty.
const maxPostStartBodyBytes = 64 * 1024

type postStartRequest struct {
	Filename *string `json:"filename"`
}

type postStartResponse struct {
	ID            string `json:"id"`
	Filename      string `json:"filename"`
	AnalysisState string `json:"analysis_state"`
}

func (h *handler) postStartEndpoint(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPostStartBodyBytes)
	filename, err := parsePostStartRequest(r)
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
	writeJSON(w, http.StatusAccepted, postStartResponse{
		ID:            analysis.ID.String(),
		Filename:      analysis.Filename,
		AnalysisState: analysis.AnalysisState,
	})
}

// parsePostStartRequest returns the filename in the request of POST /start. The
// message of the returned error is meant for the API client.
func parsePostStartRequest(r *http.Request) (string, error) {
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		return "", errors.New("Content-Type must be application/json")
	}

	var req postStartRequest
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

// isPlainFilename reports whether name names a file directly inside a
// directory.
func isPlainFilename(name string) bool {
	return name != "" && name != "." && name != ".." &&
		!strings.ContainsRune(name, '/') && !strings.ContainsRune(name, os.PathSeparator)
}

// openArchive opens filename inside the archive directory and checks that
// it's a gzip tar archive. On success, it returns the file positioned at
// its start. Otherwise, it returns a nil file, and the response status and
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
	defer gz.Close()

	_, err = tar.NewReader(gz).Next()
	return err == nil
}
