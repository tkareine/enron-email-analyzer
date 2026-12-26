package domain

import (
	"errors"
	"time"
	"uuid"
)

// AnalysisID is a dedicated type for identifying analyses to avoid mixing identifiers
// between domain types.
type AnalysisID uuid.UUID

func (i AnalysisID) String() string {
	return uuid.UUID(i).String()
}

const (
	// AnalysisStateAnalyzing is the state of an analysis in progress.
	AnalysisStateAnalyzing = "ANALYZING"
	// AnalysisStateCompleted is the state of a successfully finished analysis.
	AnalysisStateCompleted = "COMPLETED"
	// AnalysisStateFailed is the state of an analysis finished with an error.
	AnalysisStateFailed = "FAILED"
)

type Analysis struct {
	ID                AnalysisID
	Filename          string
	AnalysisState     string
	MessagesProcessed int64
	MessagesSkipped   int64
	Error             *string
	CreatedAt         time.Time
	FinishedAt        *time.Time
}

var errInvalidAnalysisID = errors.New("invalid uuid")

func ParseAnalysisID(str string) (AnalysisID, error) {
	id, err := uuid.Parse(str)
	if err != nil {
		return AnalysisID{}, errInvalidAnalysisID
	}
	return AnalysisID(id), nil
}
