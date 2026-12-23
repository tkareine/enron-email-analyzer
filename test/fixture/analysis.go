package fixture

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Analysis is a row of the analysis table.
type Analysis struct {
	ID                string
	Filename          string
	AnalysisState     string
	MessagesProcessed int64
	MessagesSkipped   int64
	Error             *string
	CreatedAt         time.Time
	FinishedAt        *time.Time
}

// IngestingAnalysis returns an analysis in progress, created at createdAt.
func IngestingAnalysis(createdAt time.Time) Analysis {
	return Analysis{
		ID:                uuid.NewString(),
		Filename:          "ingesting.tar.gz",
		AnalysisState:     "INGESTING",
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
		ID:                uuid.NewString(),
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
		ID:                uuid.NewString(),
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
