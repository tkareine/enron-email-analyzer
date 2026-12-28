package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"testing/iotest"
	"time"
	"uuid"

	"github.com/tkareine/enron-email-analyzer/internal/apitest"
	"github.com/tkareine/enron-email-analyzer/internal/domain"
	"github.com/tkareine/enron-email-analyzer/internal/fixture"
)

func TestGetStatusEndpointReturnsEmptyListWithoutAnalyses(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})

	resp := apitest.RequestGetStatus(t, env, "")

	requireResponseStatusAnalyses(t, resp)
}

func TestGetStatusEndpointReturnsAnalysesInEachState(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	completed := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	failed := fixture.FailedAnalysis(fixture.AnalysisCreatedAt.Add(time.Minute))
	analyzing := fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt.Add(2 * time.Minute))
	env.InsertAnalyses(t, completed, failed, analyzing)

	resp := apitest.RequestGetStatus(t, env, "")

	requireResponseStatusAnalyses(t, resp, analyzing, failed, completed)
}

func TestGetStatusEndpointOrdersAnalysesByNewestFirstThenID(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	oldest := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	newest := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt.Add(2 * time.Minute))
	// Created at the same time, so that only the id orders them.
	tied := fixture.CompletedAnalyses(3, fixture.AnalysisCreatedAt)
	for i, idStr := range []string{
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
	} {
		id, err := uuid.Parse(idStr)
		if err != nil {
			t.Fatalf("uuid.Parse(%v)", idStr)
		}
		tied[i].ID = id
		tied[i].CreatedAt = fixture.AnalysisCreatedAt.Add(time.Minute)
	}
	// Neither the insertion order nor its reverse is the expected order.
	env.InsertAnalyses(t, tied[1], newest, tied[2], oldest, tied[0])

	resp := apitest.RequestGetStatus(t, env, "")

	requireResponseStatusAnalyses(t, resp, newest, tied[0], tied[1], tied[2], oldest)
}

func TestGetStatusEndpointLimitsNumberOfAnalysesByCount(t *testing.T) {
	tests := []struct {
		name        string
		query       string
		numAnalyses int
		wantCount   int
	}{
		{"count defaults to 10", "", 11, 10},
		{"count is the minimum", "?count=1", 3, 1},
		{"count is greater than the default", "?count=11", 12, 11},
		{"count is the maximum", "?count=100", 101, 100},
		{"count is greater than the number of analyses", "?count=5", 3, 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
			analyses := fixture.CompletedAnalyses(tt.numAnalyses, fixture.AnalysisCreatedAt)
			env.InsertAnalyses(t, analyses...)

			resp := apitest.RequestGetStatus(t, env, tt.query)

			slices.Reverse(analyses) // Newest first
			requireResponseStatusAnalyses(t, resp, analyses[:tt.wantCount]...)
		})
	}
}

func TestGetStatusEndpointReturnsOnlyAnalysisOfGivenID(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	analyses := fixture.CompletedAnalyses(3, fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, analyses...)
	// Not the newest nor the oldest one
	want := analyses[1]

	tests := []struct {
		name  string
		query string
	}{
		{"without count", "?analysis_id=" + want.ID.String()},
		{"with count", "?analysis_id=" + want.ID.String() + "&count=2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := apitest.RequestGetStatus(t, env, tt.query)

			requireResponseStatusAnalyses(t, resp, want)
		})
	}
}

func TestGetStatusEndpointReturnsAnalysisFromLocationOfPostStart(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	fixture.WriteFile(t, env.ArchiveDir, fixture.ArchiveFilename, fixture.SmallArchive(t))
	startResp := apitest.RequestPostStartWithFilename(t, env, fixture.ArchiveFilename)
	started := apitest.RequirePostStartResponseAccepted(t, startResp, fixture.ArchiveFilename)

	resp := apitest.RequestGet(t, env, startResp.Header.Get("Location"))

	got := apitest.RequireGetStatusResponseOK(t, resp)
	if len(got.Analyses) != 1 {
		t.Fatalf("number of analyses = %d, want 1", len(got.Analyses))
	}
	analysis := got.Analyses[0]
	if analysis.ID != started.ID {
		t.Errorf("id = %q, want %q", analysis.ID, started.ID)
	}
	if analysis.Filename != fixture.ArchiveFilename {
		t.Errorf("filename = %q, want %q", analysis.Filename, fixture.ArchiveFilename)
	}
	// The analysis job may have finished already.
	if analysis.AnalysisState != "ANALYZING" && analysis.AnalysisState != "COMPLETED" {
		t.Errorf("analysis_state = %q, want ANALYZING or COMPLETED", analysis.AnalysisState)
	}
}

func TestGetStatusEndpointReturnsDetailedErrorWhenArchiveIsCorrupted(t *testing.T) {
	files := []fixture.File{
		{Name: "maildir/mann-k/inbox/1.", Content: fixture.Mail("kay.mann@enron.com", "first")},
		{Name: "maildir/mann-k/inbox/2.", Content: bytes.Repeat([]byte("x"), 4096)},
	}

	tests := []struct {
		name      string
		wantError string
		content   func(t *testing.T) []byte
	}{
		{"gzip checksum is wrong", "archive is corrupted: gzip: invalid checksum", func(t *testing.T) []byte {
			// The checksum is in the first 4 bytes of the 8-byte gzip trailer.
			archive := fixture.TarGz(t, files...)
			archive[len(archive)-8] ^= 0xff
			return archive
		}},
		{"gzip trailer is missing", "archive is corrupted: unexpected EOF", func(t *testing.T) []byte {
			archive := fixture.TarGz(t, files...)
			return archive[:len(archive)-8]
		}},
		{"tar entry is truncated", "archive is corrupted: unexpected EOF", func(t *testing.T) []byte {
			archive := fixture.Tar(t, files...)
			return fixture.Gzip(t, archive[:len(archive)/2])
		}},
		{"tar header is invalid", "archive is corrupted: archive/tar: invalid tar header", func(t *testing.T) []byte {
			// Changing the name in the header invalidates its checksum.
			archive := fixture.Tar(t, files...)
			i := bytes.Index(archive, []byte(files[1].Name))
			if i < 0 {
				t.Fatalf("tar header of %s not found", files[1].Name)
			}
			archive[i] ^= 0xff
			return fixture.Gzip(t, archive)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
			fixture.WriteFile(t, env.ArchiveDir, fixture.ArchiveFilename, tt.content(t))

			id := startAnalysis(t, env, fixture.ArchiveFilename)

			requireAnalysisFailsWithError(t, env, id, tt.wantError)
		})
	}
}

func TestGetStatusEndpointReturnsGeneralErrorWhenShuttingDown(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	fixture.WriteFile(t, env.ArchiveDir, fixture.ArchiveFilename, fixture.SmallArchive(t))
	// At shutdown, the API still serves its current requests, which may start
	// jobs.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := env.Runner.Shutdown(ctx); err != nil {
		t.Fatalf("job.Runner.Shutdown: %v", err)
	}

	id := startAnalysis(t, env, fixture.ArchiveFilename)

	requireAnalysisFailsWithError(t, env, id, "analysis was interrupted by shutdown")
}

func TestGetStatusEndpointHidesArchiveReadError(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	analysis := fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, analysis)
	content := fixture.SmallArchive(t)
	archive := io.MultiReader(
		bytes.NewReader(content[:len(content)/2]),
		iotest.ErrReader(errors.New("read /secret/path: input/output error")))
	release, ok := env.Runner.TryReserve()
	if !ok {
		t.Fatal("job.Runner.TryReserve: no free slot in an idle runner")
	}

	// Not POST /start, because a file can't be made to fail in the middle.
	env.Runner.StartAnalysis(release, domain.AnalysisID(analysis.ID), io.NopCloser(archive))

	requireAnalysisFailsWithError(t, env, analysis.ID, "internal error")
}

func TestGetStatusEndpointHidesDatabaseError(t *testing.T) {
	// The heartbeat interval is so short that the job sends a heartbeat after
	// each message.
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{HeartbeatInterval: time.Nanosecond})
	fixture.WriteFile(t, env.ArchiveDir, fixture.ArchiveFilename, fixture.SmallArchive(t))
	rejectHeartbeats(t, env)

	id := startAnalysis(t, env, fixture.ArchiveFilename)

	requireAnalysisFailsWithError(t, env, id, "internal error")
}

func TestGetStatusEndpointRejectsMalformedParameter(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	// An analysis exists, so that only the request itself is wrong.
	analysis := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, analysis)

	tests := []struct {
		name  string
		query string
	}{
		{"analysis_id is empty", "?analysis_id="},
		{"analysis_id is not a UUID", "?analysis_id=42"},
		{"analysis_id is a truncated UUID", "?analysis_id=" + analysis.ID.String()[:35]},
		{"analysis_id has trailing data", "?analysis_id=" + analysis.ID.String() + "0"},
		{"count is empty", "?count="},
		{"count is not a number", "?count=ten"},
		{"count is not an integer", "?count=1.5"},
		{"count has trailing data", "?count=10x"},
		{"count is negative", "?count=-1"},
		{"count is zero", "?count=0"},
		{"count is greater than the maximum", "?count=101"},
		{"count overflows a 64-bit integer", "?count=9223372036854775808"},
		{"count is malformed with a valid analysis_id", "?analysis_id=" + analysis.ID.String() + "&count=ten"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := apitest.RequestGetStatus(t, env, tt.query)

			apitest.RequireResponseError(t, resp, http.StatusBadRequest)
		})
	}
}

func TestGetStatusEndpointRejectsUnknownAnalysisID(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	// Another analysis exists, which the response must not fall back to.
	env.InsertAnalyses(t, fixture.CompletedAnalysis(fixture.AnalysisCreatedAt))

	resp := apitest.RequestGetStatus(t, env, "?analysis_id="+uuid.NewV4().String())

	apitest.RequireResponseError(t, resp, http.StatusNotFound)
}

// requireResponseStatusAnalyses asserts a 200 response having exactly the
// analyses of want, in order. It compares the bodies as generic JSON
// values, so that a missing field differs from a null, and a null list
// from an empty one.
func requireResponseStatusAnalyses(t *testing.T, resp *http.Response, want ...fixture.Analysis) {
	t.Helper()
	var got any
	apitest.DecodeJSONResponseOK(t, resp, &got)

	wantBody := apitest.GetStatusResponse{Analyses: []apitest.StatusAnalysis{}}
	for _, a := range want {
		wantBody.Analyses = append(wantBody.Analyses, makeStatusAnalysis(a))
	}
	wantJSON, err := json.Marshal(wantBody)
	if err != nil {
		t.Fatalf("marshal wanted body: %v", err)
	}
	var wantValue any
	if err := json.Unmarshal(wantJSON, &wantValue); err != nil {
		t.Fatalf("decode wanted body: %v", err)
	}

	if !reflect.DeepEqual(got, wantValue) {
		t.Errorf("body = %v\nwant %v", got, wantValue)
	}
}

// makeStatusAnalysis returns the representation of a in the response of
// GET /status, with timestamps in the UTC timezone.
func makeStatusAnalysis(a fixture.Analysis) apitest.StatusAnalysis {
	s := apitest.StatusAnalysis{
		ID:                a.ID.String(),
		Filename:          a.Filename,
		AnalysisState:     a.AnalysisState,
		MessagesProcessed: a.MessagesProcessed,
		MessagesSkipped:   a.MessagesSkipped,
		Error:             a.Error,
		CreatedAt:         a.CreatedAt.UTC().Format(time.RFC3339),
	}
	if a.FinishedAt != nil {
		finishedAt := a.FinishedAt.UTC().Format(time.RFC3339)
		s.FinishedAt = &finishedAt
	}
	return s
}

// startAnalysis starts an analysis of filename with POST /start, and returns
// the id of the analysis.
func startAnalysis(t *testing.T, env *apitest.TestEnv, filename string) uuid.UUID {
	t.Helper()
	started := apitest.RequirePostStartResponseAccepted(t, apitest.RequestPostStartWithFilename(t, env, filename), filename)
	id, err := uuid.Parse(started.ID)
	if err != nil {
		t.Fatalf("uuid.Parse(%q): %v", started.ID, err)
	}
	return id
}

// requireAnalysisFailsWithError waits for the analysis id to finish, and
// asserts that it failed with exactly the error want.
func requireAnalysisFailsWithError(t *testing.T, env *apitest.TestEnv, id uuid.UUID, want string) {
	t.Helper()
	got := apitest.WaitForAnalysisToFinish(t, env, id)
	if got.AnalysisState != "FAILED" {
		t.Errorf("analysis_state = %q, want FAILED", got.AnalysisState)
	}
	if got.Error == nil {
		t.Errorf("error = null, want %q", want)
	} else if *got.Error != want {
		t.Errorf("error = %q, want %q", *got.Error, want)
	}
}

// rejectHeartbeats makes the database reject the heartbeats of analyses, but
// not marking them as failed, until t finishes.
func rejectHeartbeats(t *testing.T, env *apitest.TestEnv) {
	t.Helper()
	// Not t.Context, which is canceled before the cleanup functions run.
	t.Cleanup(func() {
		_, err := env.DatabaseAdminPool.Exec(context.Background(), "drop function if exists reject_heartbeat cascade")
		if err != nil {
			t.Errorf("drop reject_heartbeat: %v", err)
		}
	})
	_, err := env.DatabaseAdminPool.Exec(
		t.Context(),
		`create function reject_heartbeat() returns trigger language plpgsql as
         $$ begin raise exception 'secret detail'; end $$;
		 create trigger reject_heartbeat before update on analysis
		 for each row when (new.analysis_state = 'ANALYZING')
		 execute function reject_heartbeat()`,
	)
	if err != nil {
		t.Fatalf("create reject_heartbeat: %v", err)
	}
}
