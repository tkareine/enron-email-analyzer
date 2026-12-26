package domain

// AnalysisResult has the metrics of an analyzed archive.
type AnalysisResult struct {
	// MessagesProcessed includes MessagesSkipped.
	MessagesProcessed int64
	// MessagesSkipped is the number of messages without a usable sender.
	MessagesSkipped int64
	// CountsBySender has the number of messages by sender.
	CountsBySender map[string]int64
}
