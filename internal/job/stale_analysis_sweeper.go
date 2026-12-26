package job

import "time"

// StartStaleAnalysisSweeper runs the stale analysis sweeper in the
// background until Shutdown. It sweeps once immediately, and then
// periodically.
func (r *Runner) StartStaleAnalysisSweeper() {
	// TODO: implement
}

// staleAnalysisSweepDelay returns the time to wait before the next sweep:
// interval with ±20% random jitter, so that many API processes don't sweep
// in lockstep.
func staleAnalysisSweepDelay(interval time.Duration) time.Duration {
	return 0 // TODO: implement
}
