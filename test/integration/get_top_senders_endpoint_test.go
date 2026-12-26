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
	Error         *string `json:"error"`
	AnalysisState *string `json:"analysis_state"`
}

func TestGetTopSendersEndpointOrdersSendersByMessageCountThenSender(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	analysis := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, analysis)
	top := fixture.AnalysisSender{Sender: "kay.mann@enron.com", MessageCount: 16735}
	tiedA := fixture.AnalysisSender{Sender: "alice@enron.com", MessageCount: 900}
	tiedB := fixture.AnalysisSender{Sender: "bob@enron.com", MessageCount: 900}
	tiedC := fixture.AnalysisSender{Sender: "carol@enron.com", MessageCount: 900}
	bottom := fixture.AnalysisSender{Sender: "aaron@enron.com", MessageCount: 1}
	// Neither the insertion order nor its reverse is the expected order.
	env.InsertAnalysisSenders(t, analysis.ID, tiedB, top, tiedC, bottom, tiedA)

	tests := []struct {
		name  string
		query string
		want  []fixture.AnalysisSender
	}{
		{"all senders", "", []fixture.AnalysisSender{top, tiedA, tiedB, tiedC, bottom}},
		{"count cuts tied senders", "?count=3", []fixture.AnalysisSender{top, tiedA, tiedB}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := requestGetTopSenders(t, env, tt.query)

			requireTopSendersResponse(t, resp, analysis, tt.want...)
		})
	}
}

func TestGetTopSendersEndpointLimitsNumberOfSendersByCount(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		numSenders int
		wantCount  int
	}{
		{"count defaults to 10", "", 11, 10},
		{"count is the minimum", "?count=1", 3, 1},
		{"count is greater than the default", "?count=11", 12, 11},
		{"count is the maximum", "?count=100", 101, 100},
		{"count is greater than the number of senders", "?count=5", 3, 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := support.NewTestEnv(t, support.TestEnvOptions{})
			analysis := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
			env.InsertAnalyses(t, analysis)
			senders := fixture.AnalysisSenders(tt.numSenders)
			inserted := slices.Clone(senders)
			slices.Reverse(inserted) // Bottom sender first
			env.InsertAnalysisSenders(t, analysis.ID, inserted...)

			resp := requestGetTopSenders(t, env, tt.query)

			requireTopSendersResponse(t, resp, analysis, senders[:tt.wantCount]...)
		})
	}
}

func TestGetTopSendersEndpointReturnsEmptyListWithoutSenders(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	// The analysis skipped every message, or its archive had none.
	analysis := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, analysis)

	resp := requestGetTopSenders(t, env, "")

	requireTopSendersResponse(t, resp, analysis)
}

func TestGetTopSendersEndpointDefaultsToLatestCompletedAnalysis(t *testing.T) {
	older := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	older.Filename = "older.tar.gz"
	newer := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt.Add(time.Minute))
	newer.Filename = "newer.tar.gz"

	olderFinishedLast := older
	finishedAt := newer.FinishedAt.Add(time.Hour)
	olderFinishedLast.FinishedAt = &finishedAt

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
		tied[i].CreatedAt = fixture.AnalysisCreatedAt
	}

	tests := []struct {
		name     string
		analyses []fixture.Analysis
		want     fixture.Analysis
	}{
		{
			name:     "newest is inserted last",
			analyses: []fixture.Analysis{older, newer},
			want:     newer,
		},
		{
			name:     "newest is inserted first",
			analyses: []fixture.Analysis{newer, older},
			want:     newer,
		},
		{
			name:     "older analysis finished last",
			analyses: []fixture.Analysis{newer, olderFinishedLast},
			want:     newer,
		},
		{
			name:     "analyses created at the same time",
			analyses: []fixture.Analysis{tied[1], tied[0], tied[2]},
			want:     tied[0],
		},
		{
			name: "newer analyses are analyzing and failed",
			analyses: []fixture.Analysis{
				older,
				newer,
				fixture.FailedAnalysis(fixture.AnalysisCreatedAt.Add(2 * time.Minute)),
				fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt.Add(3 * time.Minute)),
			},
			want: newer,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := support.NewTestEnv(t, support.TestEnvOptions{})
			env.InsertAnalyses(t, tt.analyses...)
			for _, a := range tt.analyses {
				if a.AnalysisState == "COMPLETED" {
					env.InsertAnalysisSenders(t, a.ID, senderOfAnalysis(a))
				}
			}

			resp := requestGetTopSenders(t, env, "")

			requireTopSendersResponse(t, resp, tt.want, senderOfAnalysis(tt.want))
		})
	}
}

func TestGetTopSendersEndpointReturnsSendersOfGivenAnalysisID(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	analyses := fixture.CompletedAnalyses(3, fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, analyses...)
	// Not the newest nor the oldest one
	want := analyses[1]
	senders := fixture.AnalysisSenders(3)
	env.InsertAnalysisSenders(t, want.ID, senders...)
	// The other analyses have the same top sender with a greater count, which
	// must not affect the response.
	for _, other := range []fixture.Analysis{analyses[0], analyses[2]} {
		env.InsertAnalysisSenders(t, other.ID, fixture.AnalysisSender{Sender: senders[0].Sender, MessageCount: 1000})
	}

	tests := []struct {
		name      string
		query     string
		wantCount int
	}{
		{"without count", "?analysis_id=" + want.ID.String(), 3},
		{"with count", "?analysis_id=" + want.ID.String() + "&count=2", 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := requestGetTopSenders(t, env, tt.query)

			requireTopSendersResponse(t, resp, want, senders[:tt.wantCount]...)
		})
	}
}

func TestGetTopSendersEndpointRejectsMalformedParameter(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	// A completed analysis exists, so that only the request itself is wrong.
	analysis := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, analysis)
	env.InsertAnalysisSenders(t, analysis.ID, senderOfAnalysis(analysis))

	tests := []struct {
		name  string
		query string
	}{
		{"query string has an invalid escape", "?count=%zz"},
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
			resp := requestGetTopSenders(t, env, tt.query)

			support.RequireResponseError(t, resp, http.StatusBadRequest)
		})
	}
}

func TestGetTopSendersEndpointRejectsUnknownAnalysisID(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	// Another analysis exists, which the response must not fall back to.
	analysis := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, analysis)
	env.InsertAnalysisSenders(t, analysis.ID, senderOfAnalysis(analysis))

	resp := requestGetTopSenders(t, env, "?analysis_id="+uuid.NewV4().String())

	support.RequireResponseError(t, resp, http.StatusNotFound)
}

func TestGetTopSendersEndpointRejectsWithoutCompletedAnalysis(t *testing.T) {
	tests := []struct {
		name     string
		analyses []fixture.Analysis
	}{
		{"no analyses", nil},
		{"only analyzing and failed analyses", []fixture.Analysis{
			fixture.FailedAnalysis(fixture.AnalysisCreatedAt),
			fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt.Add(time.Minute)),
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := support.NewTestEnv(t, support.TestEnvOptions{})
			env.InsertAnalyses(t, tt.analyses...)

			resp := requestGetTopSenders(t, env, "")

			support.RequireResponseError(t, resp, http.StatusNotFound)
		})
	}
}

func TestGetTopSendersEndpointRejectsGivenAnalysisNotCompleted(t *testing.T) {
	env := support.NewTestEnv(t, support.TestEnvOptions{})
	// A completed analysis exists, which the response must not fall back to.
	completed := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	analyzing := fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt)
	failed := fixture.FailedAnalysis(fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, completed, analyzing, failed)
	env.InsertAnalysisSenders(t, completed.ID, senderOfAnalysis(completed))

	for _, analysis := range []fixture.Analysis{analyzing, failed} {
		t.Run(analysis.AnalysisState, func(t *testing.T) {
			resp := requestGetTopSenders(t, env, "?analysis_id="+analysis.ID.String())

			requireErrorAnalysisNotCompletedResponse(t, resp, analysis.AnalysisState)
		})
	}
}

// requestGetTopSenders sends GET /top-senders. A non-empty query starts with
// "?".
func requestGetTopSenders(t *testing.T, env *support.TestEnv, query string) *http.Response {
	t.Helper()
	return support.RequestGet(t, env, "/top-senders"+query)
}

// senderOfAnalysis returns a sender unique to a, so that a response with
// senders of a wrong analysis is detected.
func senderOfAnalysis(a fixture.Analysis) fixture.AnalysisSender {
	return fixture.AnalysisSender{Sender: a.ID.String() + "@enron.com", MessageCount: 7}
}

// requireTopSendersResponse asserts a 200 response for analysis, having
// exactly the senders of want, in order. It compares the bodies as generic
// JSON values, so that a null list differs from an empty one.
func requireTopSendersResponse(t *testing.T, resp *http.Response, analysis fixture.Analysis, want ...fixture.AnalysisSender) {
	t.Helper()
	var got any
	support.DecodeJSONResponseOK(t, resp, &got)

	wantBody := getTopSendersResponse{
		AnalysisID: analysis.ID.String(),
		Filename:   analysis.Filename,
		Senders:    []topSender{},
	}
	for _, s := range want {
		wantBody.Senders = append(wantBody.Senders, topSender{Sender: s.Sender, MessageCount: s.MessageCount})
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

// requireErrorAnalysisNotCompletedResponse asserts a 409 response having an error
// message and the state of the analysis.
func requireErrorAnalysisNotCompletedResponse(t *testing.T, resp *http.Response, state string) {
	t.Helper()
	body := support.ReadResponseBody(t, resp)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want %d; body: %s", resp.StatusCode, http.StatusConflict, body)
	}
	support.RequireResponseJSONContentType(t, resp)

	var got errorAnalysisNotCompletedResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode body %s: %v", body, err)
	}
	if got.Error == nil || *got.Error == "" {
		t.Errorf("body = %s, want a non-empty error field", body)
	}
	if got.AnalysisState == nil || *got.AnalysisState != state {
		t.Errorf("body = %s, want analysis_state %q", body, state)
	}
}
