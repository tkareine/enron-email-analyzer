// Package job implements the analysis job lifecycle.
package job

import (
	"context"
	"errors"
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

const defaultHeartbeatInterval = time.Second

// Runner runs analysis jobs in the background, at most MaxNumJobs at a
// time, and the stale analysis sweeper.
type Runner struct {
	ctx                        context.Context
	cancel                     context.CancelFunc
	jobSlots                   chan struct{}
	wg                         sync.WaitGroup
	database                   *database.Database
	heartbeatInterval          time.Duration
	staleAnalysisSweepInterval time.Duration
}

// Config configures a Runner.
type Config struct {
	Database   *database.Database
	MaxNumJobs int
	// HeartbeatInterval is the minimum time between two updates of the
	// message counts and the heartbeat of an analysis; zero means one second.
	HeartbeatInterval time.Duration
	// StaleAnalysisSweepInterval is the time between two sweeps of stale
	// analyses, before jitter; zero means 10 seconds.
	StaleAnalysisSweepInterval time.Duration
}

// NewRunner returns a Runner. Analysis jobs use ctx, the application's
// context, not the request's.
func NewRunner(ctx context.Context, cfg Config) *Runner {
	if cfg.HeartbeatInterval == 0 {
		cfg.HeartbeatInterval = defaultHeartbeatInterval
	}
	if cfg.StaleAnalysisSweepInterval == 0 {
		cfg.StaleAnalysisSweepInterval = defaultStaleAnalysisSweepInterval
	}
	ctx, cancel := context.WithCancel(ctx)
	return &Runner{
		ctx:                        ctx,
		cancel:                     cancel,
		database:                   cfg.Database,
		heartbeatInterval:          cfg.HeartbeatInterval,
		staleAnalysisSweepInterval: cfg.StaleAnalysisSweepInterval,
		jobSlots:                   make(chan struct{}, cfg.MaxNumJobs),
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
// COMPLETED or FAILED. If the analysis has become stale, it's no longer in
// the ANALYZING state, and the job leaves it as it is.
func (r *Runner) runAnalysis(analysisID domain.AnalysisID, archive io.Reader) {
	slog.Debug("analysis job start", "analysis_id", analysisID.String())

	result, err := analyze.Archive(r.ctx, archive, r.heartbeat(analysisID))
	if err == nil {
		err = r.database.CompleteAnalysis(r.ctx, analysisID, result)
	}
	if err == nil {
		slog.Debug(
			"analysis job complete", "analysis_id", analysisID.String(),
			"messages_processed", result.MessagesProcessed,
			"messages_skipped", result.MessagesSkipped,
		)
		return
	}
	if errors.Is(err, database.ErrAnalysisNotAnalyzing) {
		slog.Warn("analysis job stopped as stale", "analysis_id", analysisID.String(), "error", err)
		return
	}
	slog.Error("analysis job failed", "analysis_id", analysisID.String(), "error", err)

	// Shutdown cancels r.ctx, but the failure must still be stored.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.ctx), failTimeout)
	defer cancel()
	if err := r.database.FailAnalysis(ctx, analysisID, r.toFailureMessage(err)); err != nil {
		slog.Error("mark analysis as failed", "analysis_id", analysisID.String(), "error", err)
	}
}

// toFailureMessage returns the reason of err for API clients. It includes
// details only if the archive is corrupted, because the details of other
// errors may reveal internals such as database addresses.
func (r *Runner) toFailureMessage(err error) string {
	switch {
	case errors.Is(err, analyze.ErrCorruptedArchive):
		return err.Error()
	case r.ctx.Err() != nil:
		return "analysis was interrupted by shutdown"
	default:
		return "internal error"
	}
}

// heartbeat returns a function that updates the message counts and the
// heartbeat of the analysis of analysisID, at most once in the heartbeat
// interval. The job calls it after each message, in its own goroutine, so
// that a job stuck reading its archive becomes stale.
func (r *Runner) heartbeat(analysisID domain.AnalysisID) func(domain.AnalysisResult) error {
	last := time.Now()
	return func(result domain.AnalysisResult) error {
		if time.Since(last) < r.heartbeatInterval {
			return nil
		}
		err := r.database.UpdateAnalysisProgress(r.ctx, analysisID, result.MessagesProcessed, result.MessagesSkipped)
		slog.Debug(
			"analysis job heartbeat", "analysis_id", analysisID.String(),
			"messages_processed", result.MessagesProcessed,
			"messages_skipped", result.MessagesSkipped,
		)
		last = time.Now()
		return err
	}
}

// Shutdown stops the current analysis jobs and the stale analysis sweeper,
// and waits for them to finish.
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
