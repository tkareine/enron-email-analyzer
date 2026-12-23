package domain

import (
	"time"

	"github.com/google/uuid"
)

type AnalysisID uuid.UUID

func (i AnalysisID) String() string {
	return uuid.UUID(i).String()
}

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
