package fixture

import (
	"fmt"
	"time"
	"uuid"
)

// Analysis is a row of the analysis table.
type Analysis struct {
	ID                uuid.UUID
	Filename          string
	AnalysisState     string
	MessagesProcessed int64
	MessagesSkipped   int64
	Error             *string
	CreatedAt         time.Time
	FinishedAt        *time.Time
}

// AnalyzingAnalysis returns an analysis in progress, created at createdAt.
func AnalyzingAnalysis(createdAt time.Time) Analysis {
	return Analysis{
		ID:                uuid.NewV4(),
		Filename:          "analyzing.tar.gz",
		AnalysisState:     "ANALYZING",
		MessagesProcessed: 214000,
		MessagesSkipped:   3,
		CreatedAt:         createdAt,
	}
}

// CompletedAnalysis returns a successfully finished analysis, created at
// createdAt.
func CompletedAnalysis(createdAt time.Time) Analysis {
	finishedAt := createdAt.Add(42 * time.Second)
	return Analysis{
		ID:                uuid.NewV4(),
		Filename:          "completed.tar.gz",
		AnalysisState:     "COMPLETED",
		MessagesProcessed: 517401,
		MessagesSkipped:   12,
		CreatedAt:         createdAt,
		FinishedAt:        &finishedAt,
	}
}

// FailedAnalysis returns an analysis finished with an error, created at
// createdAt.
func FailedAnalysis(createdAt time.Time) Analysis {
	finishedAt := createdAt.Add(7 * time.Second)
	message := "archive is corrupted"
	return Analysis{
		ID:                uuid.NewV4(),
		Filename:          "failed.tar.gz",
		AnalysisState:     "FAILED",
		MessagesProcessed: 1024,
		MessagesSkipped:   1,
		Error:             &message,
		CreatedAt:         createdAt,
		FinishedAt:        &finishedAt,
	}
}

// CompletedAnalyses returns n completed analyses, oldest first. The first
// one is created at createdAt, and the rest at one-minute intervals.
func CompletedAnalyses(n int, createdAt time.Time) []Analysis {
	analyses := make([]Analysis, n)
	for i := range analyses {
		analyses[i] = CompletedAnalysis(createdAt.Add(time.Duration(i) * time.Minute))
		analyses[i].Filename = fmt.Sprintf("completed-%d.tar.gz", i)
	}
	return analyses
}

// AnalysisSender is a row of the analysis_sender table, without the id of
// its analysis.
type AnalysisSender struct {
	Sender       string
	MessageCount int64
}

// AnalysisSenders returns n senders having distinct message counts from n
// down to 1, top sender first. The alphabetical order of the senders is the
// opposite, so that ordering by sender differs from ordering by count.
func AnalysisSenders(n int) []AnalysisSender {
	senders := make([]AnalysisSender, n)
	for i := range senders {
		count := n - i
		senders[i] = AnalysisSender{
			Sender:       fmt.Sprintf("sender-%03d@enron.com", count),
			MessageCount: int64(count),
		}
	}
	return senders
}

// SenderOfAnalysis returns a sender unique to a, so that a response with
// senders of a wrong analysis is detected.
func SenderOfAnalysis(a Analysis) AnalysisSender {
	return AnalysisSender{Sender: a.ID.String() + "@enron.com", MessageCount: 7}
}
