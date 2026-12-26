// Package job implements the analysis job lifecycle.
package job

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/tkareine/enron-email-analyzer/internal/analyze"
	"github.com/tkareine/enron-email-analyzer/internal/database"
	"github.com/tkareine/enron-email-analyzer/internal/domain"
)

// failTimeout limits marking an analysis as FAILED, so that an unavailable
// database doesn't block shutdown.
const failTimeout = 10 * time.Second

// Runner runs analysis jobs in the background, at most MaxNumJobs at a
// time.
type Runner struct {
	ctx      context.Context
	cancel   context.CancelFunc
	jobSlots chan struct{}
	wg       sync.WaitGroup
	database *database.Database
}

// Config configures a Runner.
type Config struct {
	Database   *database.Database
	MaxNumJobs int
	// HeartbeatInterval is the minimum time between two updates of the
	// message counts and the heartbeat of an analysis; zero means one second.
	HeartbeatInterval time.Duration
}

// NewRunner returns a Runner. Analysis jobs use ctx, the application's
// context, not the request's.
func NewRunner(ctx context.Context, cfg Config) *Runner {
	ctx, cancel := context.WithCancel(ctx)
	return &Runner{
		ctx:      ctx,
		cancel:   cancel,
		database: cfg.Database,
		jobSlots: make(chan struct{}, cfg.MaxNumJobs),
	}
}

// TryReserve reserves a slot for one analysis job. It returns ok=false if
// the number of current analysis jobs is equal to or greater than
// MaxNumJobs. Call release to free an unused slot; calling it more than
// once is safe.
func (r *Runner) TryReserve() (release func(), ok bool) {
	select {
	case r.jobSlots <- struct{}{}:
		return sync.OnceFunc(func() { <-r.jobSlots }), true
	default:
		return nil, false
	}
}

// StartAnalysis runs the analysis job of analysisID in the background, reading
// archive, in the slot reserved with TryReserve. The job closes archive
// and releases the slot when it finishes.
func (r *Runner) StartAnalysis(release func(), analysisID domain.AnalysisID, archive io.ReadCloser) {
	r.wg.Go(func() {
		defer release()
		defer archive.Close()
		r.runAnalysis(analysisID, archive)
	})
}

// runAnalysis analyzes an archive, and marks the analysis of analysisID as
// COMPLETED or FAILED.
func (r *Runner) runAnalysis(analysisID domain.AnalysisID, archive io.Reader) {
	result, err := analyze.Archive(r.ctx, archive)
	if err == nil {
		err = r.database.CompleteAnalysis(r.ctx, analysisID, result)
	}
	if err == nil {
		return
	}
	slog.Error("analysis job failed", "analysis_id", analysisID.String(), "error", err)

	// Shutdown cancels r.ctx, but the failure must still be stored.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.ctx), failTimeout)
	defer cancel()
	if err := r.database.FailAnalysis(ctx, analysisID, err.Error()); err != nil {
		slog.Error("mark analysis as failed", "analysis_id", analysisID.String(), "error", err)
	}
}

// Shutdown stops the current analysis jobs and waits for them to finish.
func (r *Runner) Shutdown(ctx context.Context) error {
	r.cancel()
	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
