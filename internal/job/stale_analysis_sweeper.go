package job

import (
	"log/slog"
	"math/rand/v2"
	"time"
)

const defaultStaleAnalysisSweepInterval = 10 * time.Second

// StartStaleAnalysisSweeper runs the stale analysis sweeper in the
// background until Shutdown. It sweeps once immediately, and then
// periodically.
func (r *Runner) StartStaleAnalysisSweeper() {
	r.wg.Go(func() {
		for {
			r.sweepStaleAnalyses()
			select {
			case <-r.ctx.Done():
				return
			case <-time.After(staleAnalysisSweepDelay(r.staleAnalysisSweepInterval)):
			}
		}
	})
}

// sweepStaleAnalyses marks stale analyses as FAILED. It only logs an error,
// because the next sweep tries again.
func (r *Runner) sweepStaleAnalyses() {
	ids, err := r.database.FailStaleAnalyses(r.ctx)
	if err != nil {
		if r.ctx.Err() == nil { // Shutdown isn't an error.
			slog.Error("sweep stale analyses", "error", err)
		}
		return
	}
	for _, id := range ids {
		slog.Warn("marked stale analysis as failed", "analysis_id", id.String())
	}
}

// staleAnalysisSweepDelay returns the time to wait before the next sweep:
// interval with ±20% random jitter, so that many API processes don't sweep
// in lockstep.
func staleAnalysisSweepDelay(interval time.Duration) time.Duration {
	jitter := interval / 5
	return interval - jitter + rand.N(2*jitter+1)
}
