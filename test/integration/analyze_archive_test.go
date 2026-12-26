package integration

import (
	"archive/tar"
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tkareine/enron-email-analyzer/test/fixture"
	"github.com/tkareine/enron-email-analyzer/test/support"
)

func TestAnalyzeArchiveWhenAnalysisSuccess(t *testing.T) {
	kayMann := fixture.Mail("kay.mann@enron.com", "kay")

	tests := []struct {
		name          string
		files         []fixture.File
		wantProcessed int64
		wantSkipped   int64
		wantSenders   []fixture.AnalysisSender
	}{
		{
			name: "counts messages by sender",
			files: []fixture.File{
				{Name: "maildir/mann-k/inbox/1.", Content: fixture.Mail("jeff.dasovich@enron.com", "first")},
				{Name: "maildir/mann-k/inbox/2.", Content: fixture.Mail("kay.mann@enron.com", "second")},
				{Name: "maildir/mann-k/sent/1.", Content: fixture.Mail("kay.mann@enron.com", "third")},
			},
			wantProcessed: 3,
			wantSenders: []fixture.AnalysisSender{
				{Sender: "kay.mann@enron.com", MessageCount: 2},
				{Sender: "jeff.dasovich@enron.com", MessageCount: 1},
			},
		},
		{
			name: "counts duplicate copies of a message",
			files: []fixture.File{
				{Name: "maildir/mann-k/sent/1.", Content: kayMann},
				{Name: "maildir/mann-k/all_documents/1.", Content: kayMann},
			},
			wantProcessed: 2,
			wantSenders:   []fixture.AnalysisSender{{Sender: "kay.mann@enron.com", MessageCount: 2}},
		},
		{
			name: "normalizes senders",
			files: []fixture.File{
				{Name: "maildir/mann-k/sent/1.", Content: kayMann},
				{Name: "maildir/mann-k/sent/2.", Content: fixture.Mail("Kay Mann <kay.mann@enron.com>", "display name")},
				{Name: "maildir/mann-k/sent/3.", Content: fixture.Mail("Kay.Mann@ENRON.com", "letter case")},
				{Name: "maildir/mann-k/sent/4.", Content: fixture.Mail("  kay.mann@enron.com\t", "whitespace")},
				{Name: "maildir/mann-k/sent/5.", Content: fixture.Mail(`"Mann, Kay" < Kay.Mann@enron.com >`, "all")},
			},
			wantProcessed: 5,
			wantSenders:   []fixture.AnalysisSender{{Sender: "kay.mann@enron.com", MessageCount: 5}},
		},
		{
			name: "counts damaged sender as it appears",
			files: []fixture.File{
				{Name: "maildir/ward-k/inbox/1.", Content: fixture.Mail(".ward@enron.com", "damaged")},
			},
			wantProcessed: 1,
			wantSenders:   []fixture.AnalysisSender{{Sender: ".ward@enron.com", MessageCount: 1}},
		},
		{
			name: "replaces each invalid UTF-8 and NUL byte in sender",
			files: []fixture.File{
				{Name: "maildir/mann-k/inbox/1.", Content: fixture.Mail("kay\xff\xfemann\x00@enron.com", "invalid")},
			},
			wantProcessed: 1,
			wantSenders:   []fixture.AnalysisSender{{Sender: "kay\uFFFD\uFFFDmann\uFFFD@enron.com", MessageCount: 1}},
		},
		{
			name: "uses the first From header",
			files: []fixture.File{
				{Name: "maildir/mann-k/inbox/1.", Content: []byte("From: first@enron.com\r\nFrom: second@enron.com\r\n\r\nBody.\r\n")},
			},
			wantProcessed: 1,
			wantSenders:   []fixture.AnalysisSender{{Sender: "first@enron.com", MessageCount: 1}},
		},
		{
			name: "tolerates header line without colon",
			files: []fixture.File{
				{Name: "maildir/mann-k/inbox/1.", Content: append([]byte("Header line without colon\r\n"), kayMann...)},
			},
			wantProcessed: 1,
			wantSenders:   []fixture.AnalysisSender{{Sender: "kay.mann@enron.com", MessageCount: 1}},
		},
		{
			name: "skips messages without usable sender",
			files: []fixture.File{
				{Name: "maildir/mann-k/inbox/1.", Content: kayMann},
				{Name: "maildir/mann-k/inbox/no-content", Content: nil},
				{Name: "maildir/mann-k/inbox/no-from", Content: []byte("Subject: no sender\r\n\r\nBody.\r\n")},
				{Name: "maildir/mann-k/inbox/empty-from", Content: fixture.Mail("", "empty")},
				{Name: "maildir/mann-k/inbox/from-in-body", Content: []byte("Subject: forwarded\r\n\r\nFrom: body@enron.com\r\n")},
				{Name: "maildir/mann-k/inbox/too-long-from", Content: fixture.Mail(strings.Repeat("x", 513)+"@enron.com", "long")},
				{Name: "maildir/mann-k/inbox/from-after-read-limit", Content: append([]byte("X-Padding: "+strings.Repeat("x", 64*1024)+"\r\n"), fixture.Mail("late@enron.com", "late")...)},
			},
			wantProcessed: 7,
			wantSkipped:   6,
			wantSenders:   []fixture.AnalysisSender{{Sender: "kay.mann@enron.com", MessageCount: 1}},
		},
		{
			name: "ignores entries that aren't regular files",
			files: []fixture.File{
				{Name: "maildir/mann-k/inbox/", Typeflag: tar.TypeDir},
				{Name: "maildir/mann-k/inbox/1.", Content: kayMann},
				{Name: "maildir/mann-k/inbox/2.", Typeflag: tar.TypeSymlink, Linkname: "1."},
			},
			wantProcessed: 1,
			wantSenders:   []fixture.AnalysisSender{{Sender: "kay.mann@enron.com", MessageCount: 1}},
		},
		{
			name: "completes without any messages",
			files: []fixture.File{
				{Name: "maildir/", Typeflag: tar.TypeDir},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := support.NewTestEnv(t, support.TestEnvOptions{})
			fixture.WriteFile(t, env.ArchiveDir, fixture.ArchiveFilename, fixture.TarGz(t, tt.files...))

			id := startAnalysis(t, env, fixture.ArchiveFilename)
			got := waitForAnalysisToFinish(t, env, id)

			if got.AnalysisState != "COMPLETED" {
				t.Errorf("analysis_state = %q, want COMPLETED", got.AnalysisState)
			}
			if got.Error != nil {
				t.Errorf("error = %q, want null", *got.Error)
			}
			if got.FinishedAt == nil {
				t.Error("finished_at = null, want a timestamp")
			}
			if got.MessagesProcessed != tt.wantProcessed {
				t.Errorf("messages_processed = %d, want %d", got.MessagesProcessed, tt.wantProcessed)
			}
			if got.MessagesSkipped != tt.wantSkipped {
				t.Errorf("messages_skipped = %d, want %d", got.MessagesSkipped, tt.wantSkipped)
			}

			// The analysis is now the latest completed one.
			requireTopSendersResponse(t, requestGetTopSenders(t, env, ""),
				fixture.Analysis{ID: id, Filename: fixture.ArchiveFilename}, tt.wantSenders...)
		})
	}
}

func TestAnalyzeArchiveWhenAnalysisFailureByCorruptedArchive(t *testing.T) {
	const secondName = "maildir/mann-k/inbox/2."
	// The random body doesn't compress, so that the archive is long enough
	// for its first tar header to be readable even if the end is missing.
	body := make([]byte, 256*1024)
	_, _ = rand.NewChaCha8([32]byte{}).Read(body)
	files := []fixture.File{
		{Name: "maildir/mann-k/inbox/1.", Content: fixture.Mail("kay.mann@enron.com", "first")},
		{Name: secondName, Content: append(fixture.Mail("jeff.dasovich@enron.com", "second"), body...)},
	}

	// POST /start accepts all of these, because the corruption is after the
	// first tar header.
	tests := []struct {
		name    string
		content func(t *testing.T) []byte
	}{
		{"gzip stream is truncated", func(t *testing.T) []byte {
			archive := fixture.TarGz(t, files...)
			return archive[:len(archive)/2]
		}},
		{"gzip checksum is wrong", func(t *testing.T) []byte {
			// Every tar entry is intact. The checksum is in the first 4 bytes
			// of the 8-byte gzip trailer.
			archive := fixture.TarGz(t, files...)
			archive[len(archive)-8] ^= 0xff
			return archive
		}},
		{"tar entry is truncated", func(t *testing.T) []byte {
			archive := fixture.Tar(t, files...)
			return fixture.Gzip(t, archive[:len(archive)/2])
		}},
		{"tar header is invalid", func(t *testing.T) []byte {
			// Changing the name in the header invalidates its checksum.
			archive := fixture.Tar(t, files...)
			i := bytes.Index(archive, []byte(secondName))
			if i < 0 {
				t.Fatalf("tar header of %s not found", secondName)
			}
			archive[i] ^= 0xff
			return fixture.Gzip(t, archive)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := support.NewTestEnv(t, support.TestEnvOptions{})
			previous := fixture.CompletedAnalysis(fixture.AnalysisCreatedAt)
			env.InsertAnalyses(t, previous)
			env.InsertAnalysisSenders(t, previous.ID, senderOfAnalysis(previous))
			fixture.WriteFile(t, env.ArchiveDir, fixture.ArchiveFilename, tt.content(t))

			id := startAnalysis(t, env, fixture.ArchiveFilename)
			got := waitForAnalysisToFinish(t, env, id)

			if got.AnalysisState != "FAILED" {
				t.Errorf("analysis_state = %q, want FAILED", got.AnalysisState)
			}
			if got.Error == nil || *got.Error == "" {
				t.Error("error is null or empty, want a message")
			}
			if got.FinishedAt == nil {
				t.Error("finished_at = null, want a timestamp")
			}

			// The senders counted before the failure aren't available, and
			// the previous completed analysis stays as the default.
			requireErrorAnalysisNotCompletedResponse(t,
				requestGetTopSenders(t, env, "?analysis_id="+id.String()), "FAILED")
			requireTopSendersResponse(t,
				requestGetTopSenders(t, env, ""), previous, senderOfAnalysis(previous))
		})
	}
}

// startAnalysis starts an analysis of filename with POST /start, and returns
// the id of the analysis.
func startAnalysis(t *testing.T, env *support.TestEnv, filename string) uuid.UUID {
	t.Helper()
	started := support.RequirePostStartResponseAccepted(t, requestPostStartWithFilename(t, env, filename), filename)
	id, err := uuid.Parse(started.ID)
	if err != nil {
		t.Fatalf("uuid.Parse(%q): %v", started.ID, err)
	}
	return id
}

// waitForAnalysisToFinish polls GET /status until the analysis id is no
// longer in the ANALYZING state, and returns its status.
func waitForAnalysisToFinish(t *testing.T, env *support.TestEnv, id uuid.UUID) statusAnalysis {
	t.Helper()
	const timeout = 5 * time.Second
	deadline := time.Now().Add(timeout)
	for {
		got := requireGetStatusResponseOK(t, requestGetStatus(t, env, "?analysis_id="+id.String()))
		if len(got.Analyses) != 1 {
			t.Fatalf("number of analyses = %d, want 1", len(got.Analyses))
		}
		if got.Analyses[0].AnalysisState != "ANALYZING" {
			return got.Analyses[0]
		}
		if time.Now().After(deadline) {
			t.Fatalf("analysis_state = ANALYZING for %s after the analysis was accepted, want the job to finish", timeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
