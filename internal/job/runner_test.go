package job_test

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/tkareine/enron-email-analyzer/internal/apitest"
	"github.com/tkareine/enron-email-analyzer/internal/domain"
	"github.com/tkareine/enron-email-analyzer/internal/fixture"
)

const (
	// everyMessage is a heartbeat interval so short that a job sends a
	// heartbeat after each message.
	everyMessage = time.Nanosecond

	// jobTimeout limits waiting for a job to do what a test expects.
	jobTimeout = 5 * time.Second
)

func TestJobUpdatesMessageCountsDuringAnalysis(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{HeartbeatInterval: everyMessage})
	analysis, archive := startStreamedAnalysis(t, env)

	archive.writeMessage(t, fixture.Mail("kay.mann@enron.com", "first"))
	archive.writeMessage(t, []byte("Subject: no sender\r\n\r\nBody.\r\n"))
	waitForMessageCounts(t, env, analysis, 2, 1)

	archive.writeMessage(t, fixture.Mail("kay.mann@enron.com", "third"))
	waitForMessageCounts(t, env, analysis, 3, 1)

	// The senders counted so far aren't available yet.
	apitest.RequireErrorAnalysisNotCompletedResponse(t,
		apitest.RequestGetTopSenders(t, env, "?analysis_id="+analysis.ID.String()), "ANALYZING")

	archive.close(t)

	got := apitest.WaitForAnalysisToFinish(t, env, analysis.ID)
	if got.AnalysisState != "COMPLETED" {
		t.Errorf("analysis_state = %q, want COMPLETED", got.AnalysisState)
	}
	if got.MessagesProcessed != 3 || got.MessagesSkipped != 1 {
		t.Errorf("messages processed = %d, skipped = %d, want 3 and 1", got.MessagesProcessed, got.MessagesSkipped)
	}
	apitest.RequireTopSendersResponse(t, apitest.RequestGetTopSenders(t, env, ""), analysis,
		fixture.AnalysisSender{Sender: "kay.mann@enron.com", MessageCount: 2})
}

func TestJobUpdatesHeartbeatDuringAnalysis(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{HeartbeatInterval: everyMessage})
	analysis, archive := startStreamedAnalysis(t, env)

	// The second round checks that the job keeps sending heartbeats.
	for round := 1; round <= 2; round++ {
		// The job is waiting for the next message, so it doesn't send a
		// heartbeat before the test writes one.
		_, err := env.DatabaseAdminPool.Exec(t.Context(),
			"update analysis set heartbeat_at = now() - interval '1 hour' where id = $1", analysis.ID)
		if err != nil {
			t.Fatalf("round %d: age heartbeat: %v", round, err)
		}

		archive.writeMessage(t, fixture.Mail("kay.mann@enron.com", fmt.Sprintf("round-%d", round)))

		waitForRecentHeartbeat(t, env, analysis)
	}
}

func TestJobStopsWhenAnalysisIsStale(t *testing.T) {
	env := apitest.NewTestEnv(t, apitest.TestEnvOptions{HeartbeatInterval: everyMessage})
	analysis, archive := startStreamedAnalysis(t, env)
	archive.writeMessage(t, fixture.Mail("kay.mann@enron.com", "before"))

	// Mark the analysis as the stale analysis sweeper of another API process
	// would.
	tag, err := env.DatabaseAdminPool.Exec(t.Context(),
		`update analysis
		 set analysis_state = 'FAILED', error = 'analysis job stopped sending heartbeats', finished_at = now()
		 where id = $1 and analysis_state = 'ANALYZING'`, analysis.ID)
	if err != nil {
		t.Fatalf("mark analysis as stale: %v", err)
	}
	if n := tag.RowsAffected(); n != 1 {
		t.Fatalf("analyses marked as stale = %d, want 1: the job finished too early", n)
	}
	want := requestAnalysisStatus(t, env, analysis)

	archive.writeMessagesUntilJobStops(t)

	// The job closes the archive as its last step, so the state is final.
	if got := requestAnalysisStatus(t, env, analysis); !reflect.DeepEqual(got, want) {
		t.Errorf("the stopped job changed the status of the stale analysis: %+v\nwant %+v", got, want)
	}
	var senders int
	err = env.DatabaseAdminPool.QueryRow(t.Context(),
		"select count(*) from analysis_sender where analysis_id = $1", analysis.ID).Scan(&senders)
	if err != nil {
		t.Fatalf("count senders: %v", err)
	}
	if senders != 0 {
		t.Errorf("senders of stale analysis in database = %d, want 0", senders)
	}
}

// streamedArchive is an email archive that a test writes while an analysis
// job reads it. Between the writes, the job waits for more data.
type streamedArchive struct {
	pipe               *io.PipeWriter
	gzip               *gzip.Writer
	tar                *tar.Writer
	numMessagesWritten int
}

// startStreamedAnalysis inserts an analysis without processed messages, and
// starts its job to read the returned archive.
func startStreamedAnalysis(t *testing.T, env *apitest.TestEnv) (fixture.Analysis, *streamedArchive) {
	t.Helper()
	analysis := fixture.AnalyzingAnalysis(fixture.AnalysisCreatedAt)
	analysis.MessagesProcessed = 0
	analysis.MessagesSkipped = 0
	env.InsertAnalyses(t, analysis)

	release, ok := env.Runner.TryReserve()
	if !ok {
		t.Fatal("job.Runner.TryReserve: no free slot in an idle runner")
	}
	reader, writer := io.Pipe()
	// Runs before the cleanup of env, which waits for the job to finish. A
	// job waiting for data doesn't notice that it's been canceled.
	t.Cleanup(func() { _ = writer.Close() })
	env.Runner.StartAnalysis(release, domain.AnalysisID(analysis.ID), reader)

	gzipWriter := gzip.NewWriter(writer)
	return analysis, &streamedArchive{
		pipe: writer,
		gzip: gzipWriter,
		tar:  tar.NewWriter(gzipWriter),
	}
}

// writeMessage writes a message having content, all of which becomes
// available to the job.
func (a *streamedArchive) writeMessage(t *testing.T, content []byte) {
	t.Helper()
	if err := a.tryWriteMessage(t, content); err != nil {
		t.Fatalf("write message: %v", err)
	}
}

// writeMessagesUntilJobStops writes messages until the job closes the
// archive.
func (a *streamedArchive) writeMessagesUntilJobStops(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(jobTimeout)
	for {
		err := a.tryWriteMessage(t, fixture.Mail("kay.mann@enron.com", "after"))
		if errors.Is(err, io.ErrClosedPipe) {
			return
		}
		if err != nil {
			t.Fatalf("write message: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("the job still reads messages after %s, want it to stop", jobTimeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// tryWriteMessage is like writeMessage, but returns io.ErrClosedPipe if the
// job has closed the archive.
func (a *streamedArchive) tryWriteMessage(t *testing.T, content []byte) error {
	t.Helper()
	a.numMessagesWritten++
	return a.withTimeout(t, func() error {
		err := a.tar.WriteHeader(&tar.Header{
			Typeflag: tar.TypeReg,
			Name:     fmt.Sprintf("maildir/mann-k/inbox/%d.", a.numMessagesWritten),
			Mode:     0o644,
			Size:     int64(len(content)),
		})
		if err != nil {
			return err
		}
		if _, err := a.tar.Write(content); err != nil {
			return err
		}
		if err := a.tar.Flush(); err != nil {
			return err
		}
		return a.gzip.Flush()
	})
}

// close writes the end of the archive.
func (a *streamedArchive) close(t *testing.T) {
	t.Helper()
	err := a.withTimeout(t, func() error {
		return errors.Join(a.tar.Close(), a.gzip.Close(), a.pipe.Close())
	})
	if err != nil {
		t.Fatalf("close archive: %v", err)
	}
}

// withTimeout returns the error of write. It fails t if the job doesn't read
// what's written, which would otherwise block write forever.
func (a *streamedArchive) withTimeout(t *testing.T, write func() error) error {
	t.Helper()
	timer := time.AfterFunc(jobTimeout, func() { _ = a.pipe.Close() })
	err := write()
	if !timer.Stop() {
		t.Fatalf("the job didn't read the archive in %s", jobTimeout)
	}
	return err
}

// requestAnalysisStatus returns the status of analysis from GET /status.
func requestAnalysisStatus(t *testing.T, env *apitest.TestEnv, analysis fixture.Analysis) apitest.StatusAnalysis {
	t.Helper()
	got := apitest.RequireGetStatusResponseOK(t, apitest.RequestGetStatus(t, env, "?analysis_id="+analysis.ID.String()))
	if len(got.Analyses) != 1 {
		t.Fatalf("number of analyses = %d, want 1", len(got.Analyses))
	}
	return got.Analyses[0]
}

// waitForMessageCounts polls GET /status until analysis has the given
// message counts, while its state stays ANALYZING.
func waitForMessageCounts(t *testing.T, env *apitest.TestEnv, analysis fixture.Analysis, processed, skipped int64) {
	t.Helper()
	deadline := time.Now().Add(jobTimeout)
	for {
		got := requestAnalysisStatus(t, env, analysis)
		if got.AnalysisState != "ANALYZING" {
			t.Fatalf("analysis_state = %q, want ANALYZING", got.AnalysisState)
		}
		if got.MessagesProcessed == processed && got.MessagesSkipped == skipped {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("messages processed = %d, skipped = %d after %s, want %d and %d",
				got.MessagesProcessed, got.MessagesSkipped, jobTimeout, processed, skipped)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitForRecentHeartbeat polls the database until the heartbeat of analysis
// is recent enough for the analysis not to be stale. The heartbeat isn't
// available from the API.
func waitForRecentHeartbeat(t *testing.T, env *apitest.TestEnv, analysis fixture.Analysis) {
	t.Helper()
	deadline := time.Now().Add(jobTimeout)
	for {
		var recent bool
		err := env.DatabaseAdminPool.QueryRow(t.Context(),
			"select heartbeat_at > now() - interval '30 seconds' from analysis where id = $1", analysis.ID).Scan(&recent)
		if err != nil {
			t.Fatalf("query heartbeat: %v", err)
		}
		if recent {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("heartbeat_at is still old %s after a message, want the job to update it", jobTimeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
