package domain

// AnalysisSender is the number of messages sent by a sender in an analysis.
type AnalysisSender struct {
	Sender       string
	MessageCount int64
}
