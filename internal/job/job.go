// Package job implements the analysis job lifecycle.
package job

import (
	"context"
	"io"
	"sync"

	"github.com/tkareine/enron-email-analyzer/internal/database"
	"github.com/tkareine/enron-email-analyzer/internal/domain"
)

// Runner runs analysis jobs in the background, at most MaxNumJobs at a
// time.
type Runner struct {
	ctx      context.Context
	cancel   context.CancelFunc
	jobSlots chan struct{}
	wg       sync.WaitGroup
}

// Config configures a Runner.
type Config struct {
	Database   *database.Database
	MaxNumJobs int
}

// NewRunner returns a Runner. Analysis jobs use ctx, the application's
// context, not the request's.
func NewRunner(ctx context.Context, cfg Config) *Runner {
	ctx, cancel := context.WithCancel(ctx)
	return &Runner{
		ctx:      ctx,
		cancel:   cancel,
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
		// TODO: ingest the archive, test-first with GET /status.
	})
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
