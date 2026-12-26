package integration

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/tkareine/enron-email-analyzer/test/fixture"
	"github.com/tkareine/enron-email-analyzer/test/support"
)

type getStatusResponse struct {
	Analyses []statusAnalysis `json:"analyses"`
}

type statusAnalysis struct {
	ID                string  `json:"id"`
	Filename          string  `json:"filename"`
	AnalysisState     string  `json:"analysis_state"`
	MessagesProcessed int64   `json:"messages_processed"`
	MessagesSkipped   int64   `json:"messages_skipped"`
	Error             *string `json:"error"`
	CreatedAt         string  `json:"created_at"`
	FinishedAt        *string `json:"finished_at"`
}

func TestGetStatusEndpointReturnsEmptyListWithoutAnalyses(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})

	resp := requestGetStatus(t, env, "")

	requireResponseStatusAnalyses(t, resp)
}

func TestGetStatusEndpointReturnsAnalysesInEachState(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	completed := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	failed := fixture.FailedAnalysis(fixture.AnalysisCreatedAt.Add(time.Minute))
	ingesting := fixture.IngestingAnalysis(fixture.AnalysisCreatedAt.Add(2 * time.Minute))
	env.InsertAnalyses(t, completed, failed, ingesting)

	resp := requestGetStatus(t, env, "")

	requireResponseStatusAnalyses(t, resp, ingesting, failed, completed)
}

func TestGetStatusEndpointOrdersAnalysesByNewestFirstThenID(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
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

	resp := requestGetStatus(t, env, "")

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
			env := support.NewTestEnv(t, support.TestEnvOptions{})
			analyses := fixture.CompletedAnalyses(tt.numAnalyses, fixture.AnalysisCreatedAt)
			env.InsertAnalyses(t, analyses...)

			resp := requestGetStatus(t, env, tt.query)

			slices.Reverse(analyses) // Newest first
			requireResponseStatusAnalyses(t, resp, analyses[:tt.wantCount]...)
		})
	}
}

func TestGetStatusEndpointReturnsOnlyAnalysisOfGivenID(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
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
			resp := requestGetStatus(t, env, tt.query)

			requireResponseStatusAnalyses(t, resp, want)
		})
	}
}

func TestGetStatusEndpointReturnsAnalysisFromLocationOfPostStart(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	fixture.WriteFile(t, env.ArchiveDir, fixture.ArchiveFilename, fixture.SmallArchive(t))
	startResp := requestPostStartWithFilename(t, env, fixture.ArchiveFilename)
	started := support.RequirePostStartResponseAccepted(t, startResp, fixture.ArchiveFilename)

	resp := support.RequestGet(t, env, startResp.Header.Get("Location"))

	got := requireGetStatusResponseOK(t, resp)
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
	if analysis.AnalysisState != "INGESTING" && analysis.AnalysisState != "COMPLETED" {
		t.Errorf("analysis_state = %q, want INGESTING or COMPLETED", analysis.AnalysisState)
	}
}

func TestGetStatusEndpointRejectsMalformedParameter(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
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
			resp := requestGetStatus(t, env, tt.query)

			support.RequireResponseError(t, resp, http.StatusBadRequest)
		})
	}
}

func TestGetStatusEndpointRejectsUnknownAnalysisID(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	// Another analysis exists, which the response must not fall back to.
	env.InsertAnalyses(t, fixture.CompletedAnalysis(fixture.AnalysisCreatedAt))

	resp := requestGetStatus(t, env, "?analysis_id="+uuid.NewV4().String())

	support.RequireResponseError(t, resp, http.StatusNotFound)
}

// requestGetStatus sends GET /status. A non-empty query starts with "?".
func requestGetStatus(t *testing.T, env *support.TestEnv, query string) *http.Response {
	t.Helper()
	return support.RequestGet(t, env, "/status"+query)
}

// requireGetStatusResponseOK asserts a 200 response, and returns its body.
func requireGetStatusResponseOK(t *testing.T, resp *http.Response) getStatusResponse {
	t.Helper()
	var got getStatusResponse
	support.DecodeJSONResponseOK(t, resp, &got)
	return got
}

// requireResponseStatusAnalyses asserts a 200 response having exactly the
// analyses of want, in order. It compares the bodies as generic JSON
// values, so that a missing field differs from a null, and a null list
// from an empty one.
func requireResponseStatusAnalyses(t *testing.T, resp *http.Response, want ...fixture.Analysis) {
	t.Helper()
	var got any
	support.DecodeJSONResponseOK(t, resp, &got)

	wantBody := getStatusResponse{Analyses: []statusAnalysis{}}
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
func makeStatusAnalysis(a fixture.Analysis) statusAnalysis {
	s := statusAnalysis{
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
