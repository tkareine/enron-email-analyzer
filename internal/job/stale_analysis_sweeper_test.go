package job_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/tkareine/enron-email-analyzer/internal/apitest"
	"github.com/tkareine/enron-email-analyzer/internal/fixture"
)

const (
	// staleAnalysisSweepOnce is a sweep interval so long that only the sweep
	// at the start of the sweeper happens during a test.
	staleAnalysisSweepOnce = time.Hour

	// staleAnalysisSweepOften is a sweep interval so short that a test can
	// wait for many sweeps.
	staleAnalysisSweepOften = 10 * time.Millisecond

	// staleAge is the age of a heartbeat just past the limit of 30 seconds.
	staleAge = 31 * time.Second

	// freshAge is the age of a heartbeat within the limit, with enough margin
	// for a slow test.
	freshAge = 15 * time.Second

	staleError = "analysis job stopped sending heartbeats"
)

func TestStaleAnalysisSweeperFailsOnlyStaleAnalysesAtStart(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{StaleAnalysisSweepInterval: staleAnalysisSweepOnce})
	stale := []fixture.Analysis{
		insertAnalysisWithHeartbeat(t, env, fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt), staleAge),
		insertAnalysisWithHeartbeat(t, env, fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt), 24*time.Hour),
	}
	others := []fixture.Analysis{
		insertAnalysisWithHeartbeat(t, env, fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt), freshAge),
		insertAnalysisWithHeartbeat(t, env, fixture.CompletedAnalysis(fixture.AnalysisCreatedAt), 24*time.Hour),
		insertAnalysisWithHeartbeat(t, env, fixture.FailedAnalysis(fixture.AnalysisCreatedAt), 24*time.Hour),
	}
	staleBefore := requestAnalysisStatuses(t, env, stale)
	othersBefore := requestAnalysisStatuses(t, env, others)

	env.Runner.StartStaleAnalysisSweeper()

	for i, a := range stale {
		got := apitest.WaitForAnalysisToFinish(t, env, a.ID)
		if got.FinishedAt == nil {
			t.Errorf("finished_at of stale analysis %d = null, want a timestamp", i)
		}
		// Everything else stays, such as the message counts.
		want := staleBefore[i]
		want.AnalysisState = "FAILED"
		want.Error = new(staleError)
		want.FinishedAt = got.FinishedAt
		if !reflect.DeepEqual(got, want) {
			t.Errorf("status of stale analysis %d = %s\nwant %s", i, toJSON(t, got), toJSON(t, want))
		}
	}
	// One statement sweeps all analyses, so the others have been skipped.
	if got := requestAnalysisStatuses(t, env, others); !reflect.DeepEqual(got, othersBefore) {
		t.Errorf("statuses of other analyses = %s\nwant them unchanged: %s", toJSON(t, got), toJSON(t, othersBefore))
	}
}

func TestStaleAnalysisSweeperSweepsPeriodically(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{StaleAnalysisSweepInterval: staleAnalysisSweepOften})
	env.Runner.StartStaleAnalysisSweeper()

	// Each analysis is inserted after the previous one has been swept, so
	// each needs a later sweep.
	for range 3 {
		stale := insertAnalysisWithHeartbeat(t, env, fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt), staleAge)

		requireStaleAnalysisFailed(t, env, stale)
	}
}

func TestStaleAnalysisSweeperStopsAtShutdown(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{StaleAnalysisSweepInterval: staleAnalysisSweepOften})
	env.Runner.StartStaleAnalysisSweeper()
	// Make sure that the sweeper is running before stopping it.
	requireStaleAnalysisFailed(t, env,
		insertAnalysisWithHeartbeat(t, env, fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt), staleAge))

	shutdownRunner(t, env)

	stale := insertAnalysisWithHeartbeat(t, env, fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt), staleAge)
	time.Sleep(20 * staleAnalysisSweepOften)
	if got := requestAnalysisStatus(t, env, stale); got.AnalysisState != "ANALYZING" {
		t.Errorf("analysis_state = %q after shutdown, want ANALYZING: the sweeper still runs", got.AnalysisState)
	}
}

func TestStaleAnalysisSweepersOfManyProcessesFailEachStaleAnalysisOnce(t *testing.T) {
	logs := captureLogs(t)
	// The environments share the database, as API processes do. Create all of
	// them first, because creating one empties the database.
	envs := make([]*apitest.TestEnv, 3)
	for i := range envs {
		envs[i] = apitest.NewTestEnv(t, apitest.TestEnvOptions{StaleAnalysisSweepInterval: staleAnalysisSweepOften})
	}
	stale := make([]fixture.Analysis, 50)
	for i := range stale {
		stale[i] = insertAnalysisWithHeartbeat(t, envs[0], fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt), staleAge)
	}

	for _, env := range envs {
		env.Runner.StartStaleAnalysisSweeper()
	}

	for _, a := range stale {
		requireStaleAnalysisFailed(t, envs[0], a)
	}
	// The sweepers log after updating the database.
	deadline := time.Now().Add(jobTimeout)
	for len(logs.warningsByAnalysis(t)) < len(stale) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	// Let the sweepers sweep again, which must not find the same analyses.
	time.Sleep(20 * staleAnalysisSweepOften)
	for _, env := range envs {
		shutdownRunner(t, env)
	}

	// A sweeper logs the analyses it marked as failed, so the logs tell how
	// many times each was marked.
	warnings := logs.warningsByAnalysis(t)
	for _, a := range stale {
		if n := warnings[a.ID.String()]; n != 1 {
			t.Errorf("warnings with analysis_id %s = %d, want 1", a.ID, n)
		}
	}
	if len(warnings) != len(stale) {
		t.Errorf("analyses having warnings = %d, want %d", len(warnings), len(stale))
	}
}

// insertAnalysisWithHeartbeat inserts a with a heartbeat that is age old by
// the database clock, and returns a.
func insertAnalysisWithHeartbeat(t *testing.T, env *apitest.TestEnv, a fixture.Analysis, age time.Duration) fixture.Analysis {
	t.Helper()
	env.InsertAnalyses(t, a)
	_, err := env.DatabaseAdminPool.Exec(t.Context(),
		"update analysis set heartbeat_at = now() - $2::interval where id = $1", a.ID, age)
	if err != nil {
		t.Fatalf("set heartbeat of analysis %s: %v", a.ID, err)
	}
	return a
}

// requireStaleAnalysisFailed waits for a to finish, and asserts that the
// sweeper marked it as failed.
func requireStaleAnalysisFailed(t *testing.T, env *apitest.TestEnv, a fixture.Analysis) {
	t.Helper()
	got := apitest.WaitForAnalysisToFinish(t, env, a.ID)
	if got.AnalysisState != "FAILED" || got.Error == nil || *got.Error != staleError {
		t.Fatalf("status = %s, want analysis_state FAILED and error %q", toJSON(t, got), staleError)
	}
}

func requestAnalysisStatuses(t *testing.T, env *apitest.TestEnv, analyses []fixture.Analysis) []apitest.StatusAnalysis {
	t.Helper()
	statuses := make([]apitest.StatusAnalysis, len(analyses))
	for i, a := range analyses {
		statuses[i] = requestAnalysisStatus(t, env, a)
	}
	return statuses
}

func shutdownRunner(t *testing.T, env *apitest.TestEnv) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), jobTimeout)
	defer cancel()
	if err := env.Runner.Shutdown(ctx); err != nil {
		t.Fatalf("job.Runner.Shutdown: %v", err)
	}
}

// toJSON formats v for a failure message, showing the values of pointers.
func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

// capturedLogs has log records as lines of JSON.
type capturedLogs struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// captureLogs captures the records of the default logger until t finishes.
func captureLogs(t *testing.T) *capturedLogs {
	t.Helper()
	logs := &capturedLogs{}
	// slog.SetDefault also changes the log package, which the original
	// logger writes to.
	logger, writer, flags := slog.Default(), log.Writer(), log.Flags()
	t.Cleanup(func() {
		slog.SetDefault(logger)
		log.SetOutput(writer)
		log.SetFlags(flags)
	})
	slog.SetDefault(slog.New(slog.NewJSONHandler(logs, nil)))
	return logs
}

// Write implements io.Writer.
func (l *capturedLogs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

// warningsByAnalysis returns the number of records at the warning level by
// their analysis_id attribute.
func (l *capturedLogs) warningsByAnalysis(t *testing.T) map[string]int {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	counts := map[string]int{}
	for line := range bytes.Lines(l.buf.Bytes()) {
		var record struct {
			Level      string `json:"level"`
			AnalysisID string `json:"analysis_id"`
		}
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatalf("decode log record %s: %v", line, err)
		}
		if _, err := uuid.Parse(record.AnalysisID); err == nil && record.Level == "WARN" {
			counts[record.AnalysisID]++
		}
	}
	return counts
}
