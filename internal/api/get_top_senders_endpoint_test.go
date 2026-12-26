package api_test

import (
	"net/http"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/tkareine/enron-email-analyzer/internal/apitest"
	"github.com/tkareine/enron-email-analyzer/internal/fixture"
)

func TestGetTopSendersEndpointOrdersSendersByMessageCountThenSender(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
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
			resp := apitest.RequestGetTopSenders(t, env, tt.query)

			apitest.RequireTopSendersResponse(t, resp, analysis, tt.want...)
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
			env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
			analysis := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
			env.InsertAnalyses(t, analysis)
			senders := fixture.AnalysisSenders(tt.numSenders)
			inserted := slices.Clone(senders)
			slices.Reverse(inserted) // Bottom sender first
			env.InsertAnalysisSenders(t, analysis.ID, inserted...)

			resp := apitest.RequestGetTopSenders(t, env, tt.query)

			apitest.RequireTopSendersResponse(t, resp, analysis, senders[:tt.wantCount]...)
		})
	}
}

func TestGetTopSendersEndpointReturnsEmptyListWithoutSenders(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	// The analysis skipped every message, or its archive had none.
	analysis := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, analysis)

	resp := apitest.RequestGetTopSenders(t, env, "")

	apitest.RequireTopSendersResponse(t, resp, analysis)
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
			env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
			env.InsertAnalyses(t, tt.analyses...)
			for _, a := range tt.analyses {
				if a.AnalysisState == "COMPLETED" {
					env.InsertAnalysisSenders(t, a.ID, fixture.SenderOfAnalysis(a))
				}
			}

			resp := apitest.RequestGetTopSenders(t, env, "")

			apitest.RequireTopSendersResponse(t, resp, tt.want, fixture.SenderOfAnalysis(tt.want))
		})
	}
}

func TestGetTopSendersEndpointReturnsSendersOfGivenAnalysisID(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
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
			resp := apitest.RequestGetTopSenders(t, env, tt.query)

			apitest.RequireTopSendersResponse(t, resp, want, senders[:tt.wantCount]...)
		})
	}
}

func TestGetTopSendersEndpointRejectsMalformedParameter(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	// A completed analysis exists, so that only the request itself is wrong.
	analysis := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, analysis)
	env.InsertAnalysisSenders(t, analysis.ID, fixture.SenderOfAnalysis(analysis))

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
			resp := apitest.RequestGetTopSenders(t, env, tt.query)

			apitest.RequireResponseError(t, resp, http.StatusBadRequest)
		})
	}
}

func TestGetTopSendersEndpointRejectsUnknownAnalysisID(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	// Another analysis exists, which the response must not fall back to.
	analysis := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, analysis)
	env.InsertAnalysisSenders(t, analysis.ID, fixture.SenderOfAnalysis(analysis))

	resp := apitest.RequestGetTopSenders(t, env, "?analysis_id="+uuid.NewV4().String())

	apitest.RequireResponseError(t, resp, http.StatusNotFound)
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
			env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
			env.InsertAnalyses(t, tt.analyses...)

			resp := apitest.RequestGetTopSenders(t, env, "")

			apitest.RequireResponseError(t, resp, http.StatusNotFound)
		})
	}
}

func TestGetTopSendersEndpointRejectsGivenAnalysisNotCompleted(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{})
	// A completed analysis exists, which the response must not fall back to.
	completed := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
	analyzing := fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt)
	failed := fixture.FailedAnalysis(fixture.AnalysisCreatedAt)
	env.InsertAnalyses(t, completed, analyzing, failed)
	env.InsertAnalysisSenders(t, completed.ID, fixture.SenderOfAnalysis(completed))

	for _, analysis := range []fixture.Analysis{analyzing, failed} {
		t.Run(analysis.AnalysisState, func(t *testing.T) {
			resp := apitest.RequestGetTopSenders(t, env, "?analysis_id="+analysis.ID.String())

			apitest.RequireErrorAnalysisNotCompletedResponse(t, resp, analysis.AnalysisState)
		})
	}
}
