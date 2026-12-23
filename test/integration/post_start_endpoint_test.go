package integration

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tkareine/enron-email-analyzer/test/fixture"
	"github.com/tkareine/enron-email-analyzer/test/support"
)

const archiveFilename = "enron_mail_20150507.tar.gz"

type startResponse struct {
	ID            string `json:"id"`
	Filename      string `json:"filename"`
	AnalysisState string `json:"analysis_state"`
}

type errorResponse struct {
	Error *string `json:"error"`
}

func TestPostStartEndpointAcceptsArchive(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	fixture.WriteFile(t, env.ArchiveDir, archiveFilename, fixture.SmallArchive(t))

	resp := requestPostStartWithFilename(t, env, archiveFilename)

	got := requireResponseAccepted(t, resp, archiveFilename)
	requireDatabaseAnalysisRow(t, env, got.ID, archiveFilename)
	if n := env.CountAnalyses(t); n != 1 {
		t.Errorf("analyses in database = %d, want 1", n)
	}
}

func TestPostStartEndpointCreatesNewAnalysisForEachRequestOfSameFile(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	fixture.WriteFile(t, env.ArchiveDir, archiveFilename, fixture.SmallArchive(t))

	first := requireResponseAccepted(t, requestPostStartWithFilename(t, env, archiveFilename), archiveFilename)
	second := requireResponseAccepted(t, requestPostStartWithFilename(t, env, archiveFilename), archiveFilename)

	if first.ID == second.ID {
		t.Errorf("both requests got analysis id %s, want distinct ids", first.ID)
	}
	requireDatabaseAnalysisRow(t, env, first.ID, archiveFilename)
	requireDatabaseAnalysisRow(t, env, second.ID, archiveFilename)
	if n := env.CountAnalyses(t); n != 2 {
		t.Errorf("analyses in database = %d, want 2", n)
	}
}

func TestPostStartEndpointAcceptsRelativeSymlinkPointingWithinArchiveDir(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	fixture.WriteFile(t, env.ArchiveDir, archiveFilename, fixture.SmallArchive(t))
	const link = "latest.tar.gz"
	if err := os.Symlink(archiveFilename, filepath.Join(env.ArchiveDir, link)); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	resp := requestPostStartWithFilename(t, env, link)

	got := requireResponseAccepted(t, resp, link)
	requireDatabaseAnalysisRow(t, env, got.ID, link)
}

func TestPostStartEndpointRejectsBadRequest(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
	}{
		{"body is not JSON", "application/json", `filename=` + archiveFilename},
		{"body is empty", "application/json", ``},
		{"body is truncated JSON", "application/json", `{"filename": "` + archiveFilename},
		{"body is a JSON array", "application/json", `["` + archiveFilename + `"]`},
		{"body has trailing data after the JSON object", "application/json", `{"filename": "` + archiveFilename + `"} trailing`},
		{"body has two JSON objects", "application/json", `{"filename": "` + archiveFilename + `"}{"filename": "` + archiveFilename + `"}`},
		{"Content-Type is missing", "", `{"filename": "` + archiveFilename + `"}`},
		{"Content-Type is not JSON", "text/plain", `{"filename": "` + archiveFilename + `"}`},
		{"filename is missing", "application/json", `{}`},
		{"filename is null", "application/json", `{"filename": null}`},
		{"filename is not a string", "application/json", `{"filename": 42}`},
		{"filename is empty", "application/json", `{"filename": ""}`},
		{"filename is dot", "application/json", `{"filename": "."}`},
		{"filename is dot-dot", "application/json", `{"filename": ".."}`},
		{"filename is a relative path", "application/json", `{"filename": "sub/` + archiveFilename + `"}`},
		{"filename is a parent path", "application/json", `{"filename": "../` + archiveFilename + `"}`},
		{"filename is an absolute path", "application/json", `{"filename": "/etc/passwd"}`},
		{"filename ends with a path separator", "application/json", `{"filename": "` + archiveFilename + `/"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := support.NewTestEnv(t, support.TestEnvOptions{})
			// A valid archive exists, so that only the request itself is
			// wrong.
			fixture.WriteFile(t, env.ArchiveDir, archiveFilename, fixture.SmallArchive(t))

			resp := requestPostStart(t, env, tt.contentType, tt.body)

			requireResponseError(t, resp, http.StatusBadRequest)
			requireDatabaseNoAnalyses(t, env)
		})
	}
}

func TestPostStartEndpointRejectsFilenameNotMatchingRegularFile(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		setup    func(t *testing.T, archiveDir string)
	}{
		{
			name:     "file doesn't exist",
			filename: archiveFilename,
			setup:    func(t *testing.T, archiveDir string) {},
		},
		{
			name:     "file is a directory",
			filename: archiveFilename,
			setup: func(t *testing.T, archiveDir string) {
				if err := os.Mkdir(filepath.Join(archiveDir, archiveFilename), 0o755); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
			},
		},
		{
			name:     "file is a FIFO",
			filename: archiveFilename,
			setup: func(t *testing.T, archiveDir string) {
				path := filepath.Join(archiveDir, archiveFilename)
				if err := syscall.Mkfifo(path, 0o644); err != nil {
					t.Fatalf("mkfifo: %v", err)
				}
				// If the API wrongly opens the FIFO, it blocks until there's
				// a writer. Unblock it, so that the server can close. Without
				// a blocked reader, opening fails, as expected.
				t.Cleanup(func() {
					if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
						_ = f.Close()
					}
				})
			},
		},
		{
			name:     "file is a dangling relative symlink",
			filename: archiveFilename,
			setup: func(t *testing.T, archiveDir string) {
				if err := os.Symlink("missing.tar.gz", filepath.Join(archiveDir, archiveFilename)); err != nil {
					t.Fatalf("symlink: %v", err)
				}
			},
		},
		{
			name:     "file is an absolute symlink pointing within archive dir",
			filename: "latest.tar.gz",
			setup: func(t *testing.T, archiveDir string) {
				target := fixture.WriteFile(t, archiveDir, archiveFilename, fixture.SmallArchive(t))
				if err := os.Symlink(target, filepath.Join(archiveDir, "latest.tar.gz")); err != nil {
					t.Fatalf("symlink: %v", err)
				}
			},
		},
		{
			name:     "file is an absolute symlink pointing outside archive dir",
			filename: archiveFilename,
			setup: func(t *testing.T, archiveDir string) {
				outside := fixture.WriteFile(t, t.TempDir(), archiveFilename, fixture.SmallArchive(t))
				if err := os.Symlink(outside, filepath.Join(archiveDir, archiveFilename)); err != nil {
					t.Fatalf("symlink: %v", err)
				}
			},
		},
		{
			name:     "file is a relative symlink pointing outside archive dir",
			filename: archiveFilename,
			setup: func(t *testing.T, archiveDir string) {
				outside := fixture.WriteFile(t, t.TempDir(), archiveFilename, fixture.SmallArchive(t))
				target, err := filepath.Rel(archiveDir, outside)
				if err != nil {
					t.Fatalf("relative path: %v", err)
				}
				if err := os.Symlink(target, filepath.Join(archiveDir, archiveFilename)); err != nil {
					t.Fatalf("symlink: %v", err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := support.NewTestEnv(t, support.TestEnvOptions{})
			tt.setup(t, env.ArchiveDir)

			resp := requestPostStartWithFilename(t, env, tt.filename)

			requireResponseError(t, resp, http.StatusNotFound)
			requireDatabaseNoAnalyses(t, env)
		})
	}
}

func TestPostStartEndpointRejectsFileNotGzipTarArchive(t *testing.T) {
	tests := []struct {
		name    string
		content func(t *testing.T) []byte
	}{
		{"file is empty", func(t *testing.T) []byte { return nil }},
		{"file is plain text", func(t *testing.T) []byte { return fixture.Mail("kay.mann@enron.com", "plain") }},
		{"file is an uncompressed tar archive", func(t *testing.T) []byte {
			return fixture.Tar(t, fixture.File{Name: "maildir/mann-k/inbox/1.", Content: fixture.Mail("kay.mann@enron.com", "tar")})
		}},
		{"file is gzip but not a tar archive", func(t *testing.T) []byte {
			return fixture.Gzip(t, fixture.Mail("kay.mann@enron.com", "gzip"))
		}},
		{"file is gzip but not a tar archive, with content longer than a tar header", func(t *testing.T) []byte {
			// A tar header is 512 bytes. Longer content can't be rejected
			// merely for being too short.
			return fixture.Gzip(t, fixture.Mail("kay.mann@enron.com", strings.Repeat("x", 1024)))
		}},
		{"file has a truncated gzip header", func(t *testing.T) []byte {
			return fixture.SmallArchive(t)[:5]
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := support.NewTestEnv(t, support.TestEnvOptions{})
			fixture.WriteFile(t, env.ArchiveDir, archiveFilename, tt.content(t))

			resp := requestPostStartWithFilename(t, env, archiveFilename)

			requireResponseError(t, resp, http.StatusUnprocessableEntity)
			requireDatabaseNoAnalyses(t, env)
		})
	}
}

func TestPostStartEndpointRejectsWhenMaxNumJobsIsReached(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{MaxNumJobs: 1})
	fixture.WriteFile(t, env.ArchiveDir, archiveFilename, fixture.SmallArchive(t))

	// Occupy the only job slot, as a long-running analysis job would.
	release, ok := env.Runner.TryReserve()
	if !ok {
		t.Fatal("job.Runner.TryReserve: no free slot in an idle runner")
	}

	resp := requestPostStartWithFilename(t, env, archiveFilename)

	requireResponseError(t, resp, http.StatusServiceUnavailable)
	requireDatabaseNoAnalyses(t, env)

	// Once the slot is free, the same request is accepted.
	release()

	resp = requestPostStartWithFilename(t, env, archiveFilename)

	got := requireResponseAccepted(t, resp, archiveFilename)
	requireDatabaseAnalysisRow(t, env, got.ID, archiveFilename)
}

func TestPostStartEndpointAcceptsNewAnalysisAfterPreviousJobFinishes(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{MaxNumJobs: 1})
	fixture.WriteFile(t, env.ArchiveDir, archiveFilename, fixture.SmallArchive(t))

	first := requireResponseAccepted(t, requestPostStartWithFilename(t, env, archiveFilename), archiveFilename)

	// The first job runs in the background, so the only job slot may still
	// be occupied for a while.
	const timeout = 10 * time.Second
	deadline := time.Now().Add(timeout)
	resp := requestPostStartWithFilename(t, env, archiveFilename)
	for resp.StatusCode == http.StatusServiceUnavailable {
		if time.Now().After(deadline) {
			t.Fatalf("status = %d for %s after the first analysis was accepted, want the finished job to free its slot", resp.StatusCode, timeout)
		}
		time.Sleep(10 * time.Millisecond)
		resp = requestPostStartWithFilename(t, env, archiveFilename)
	}

	second := requireResponseAccepted(t, resp, archiveFilename)
	requireDatabaseAnalysisRow(t, env, first.ID, archiveFilename)
	requireDatabaseAnalysisRow(t, env, second.ID, archiveFilename)
	if n := env.CountAnalyses(t); n != 2 {
		t.Errorf("analyses in database = %d, want 2", n)
	}
}

func requestPostStartWithFilename(t *testing.T, env *support.TestEnv, filename string) *http.Response {
	return requestPostStart(t, env, "application/json", makeRequestBody(t, filename))
}

// requestPostStart sends POST /start. An empty contentType omits the
// Content-Type header.
func requestPostStart(t *testing.T, env *support.TestEnv, contentType, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, env.Server.URL+"/start", strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := env.Server.Client().Do(req)
	if err != nil {
		t.Fatalf("POST /start: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func makeRequestBody(t *testing.T, filename string) string {
	t.Helper()
	b, err := json.Marshal(map[string]string{"filename": filename})
	if err != nil {
		t.Fatalf("marshal request body: %v", err)
	}
	return string(b)
}

// requireResponseAccepted asserts a 202 response for an analysis of filename, and
// returns its body.
func requireResponseAccepted(t *testing.T, resp *http.Response, filename string) startResponse {
	t.Helper()
	body := readResponseBody(t, resp)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want %d; body: %s", resp.StatusCode, http.StatusAccepted, body)
	}
	requireResponseJSONContentType(t, resp)

	var got startResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode body %s: %v", body, err)
	}

	id, err := uuid.Parse(got.ID)
	if err != nil {
		t.Fatalf("id = %q, want a UUID: %v", got.ID, err)
	}
	if version := id[6] >> 4; version != 4 {
		t.Errorf("id = %q, version %d, want UUIDv4", got.ID, version)
	}
	if got.Filename != filename {
		t.Errorf("filename = %q, want %q", got.Filename, filename)
	}
	if got.AnalysisState != "INGESTING" {
		t.Errorf("analysis_state = %q, want INGESTING", got.AnalysisState)
	}
	if loc, want := resp.Header.Get("Location"), "/status?analysis_id="+got.ID; loc != want {
		t.Errorf("Location = %q, want %q", loc, want)
	}
	return got
}

// requireResponseError asserts an error response with status and a body of the
// form {"error": "…"}.
func requireResponseError(t *testing.T, resp *http.Response, status int) {
	t.Helper()
	body := readResponseBody(t, resp)
	if resp.StatusCode != status {
		t.Fatalf("status = %d, want %d; body: %s", resp.StatusCode, status, body)
	}
	requireResponseJSONContentType(t, resp)

	var got errorResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode body %s: %v", body, err)
	}
	if got.Error == nil || *got.Error == "" {
		t.Errorf("body = %s, want a non-empty error field", body)
	}
}

func requireResponseJSONContentType(t *testing.T, resp *http.Response) {
	t.Helper()
	ct := resp.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil || mediaType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

// requireDatabaseAnalysisRow asserts that the database has the analysis id of
// filename. The analysis job may have finished already, but it must not
// have failed.
func requireDatabaseAnalysisRow(t *testing.T, env *support.TestEnv, id, filename string) {
	t.Helper()
	var gotFilename, gotState string
	err := env.DatabaseAdminPool.QueryRow(t.Context(),
		"select filename, analysis_state::text from analysis where id = $1", id,
	).Scan(&gotFilename, &gotState)
	if errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("analysis %s not found in database", id)
	}
	if err != nil {
		t.Fatalf("query analysis %s: %v", id, err)
	}
	if gotFilename != filename {
		t.Errorf("analysis %s filename = %q, want %q", id, gotFilename, filename)
	}
	if gotState != "INGESTING" && gotState != "COMPLETED" {
		t.Errorf("analysis %s analysis_state = %q, want INGESTING or COMPLETED", id, gotState)
	}
}

// requireDatabaseNoAnalyses asserts that a rejected request left no state behind.
func requireDatabaseNoAnalyses(t *testing.T, env *support.TestEnv) {
	t.Helper()
	if n := env.CountAnalyses(t); n != 0 {
		t.Errorf("analyses in database = %d, want 0", n)
	}
}

func readResponseBody(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return body
}
