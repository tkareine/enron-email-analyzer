// Package job implements the analysis job lifecycle.
package job

import (
	"context"

	"enron-email-analyzer/internal/database"
)

// Runner runs analysis jobs in the background, at most MaxNumJobs at a
// time.
type Runner struct{}

// Config configures a Runner.
type Config struct {
	Database   *database.Database
	MaxNumJobs int
}

// NewRunner returns a Runner. Analysis jobs use ctx, the application's
// context, not the request's.
func NewRunner(ctx context.Context, cfg Config) *Runner {
	return &Runner{}
}

// TryReserve reserves a slot for one analysis job. It returns ok=false if
// the number of current analysis jobs is equal to or greater than
// MaxNumJobs. Call release to free an unused slot.
func (r *Runner) TryReserve() (release func(), ok bool) {
	return func() {}, false
}

// Shutdown stops the current analysis jobs, marking their analyses as
// FAILED, and waits for them to finish.
func (r *Runner) Shutdown(ctx context.Context) error {
	return database.ErrNotImplemented
}
