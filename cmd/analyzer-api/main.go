// Command analyzer-api runs the Analyzer API web server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tkareine/enron-email-analyzer/internal/api"
	"github.com/tkareine/enron-email-analyzer/internal/database"
	"github.com/tkareine/enron-email-analyzer/internal/job"
)

const (
	// shutdownTimeout limits the time to exit cleanly after the first
	// SIGTERM.
	shutdownTimeout = 30 * time.Second
	// readTimeout limits reading a request, so that slow clients don't hold
	// connections open. Request bodies are small.
	readTimeout = 10 * time.Second
)

func main() {
	setLogLevel(slog.LevelInfo)
	if err := run(); err != nil {
		slog.Error("analyzer-api crashed", "error", err)
		os.Exit(1)
	}
}

// setLogLevel makes the default logger write JSON to stdout, starting from
// the given level.
func setLogLevel(level slog.Level) {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})))
}

// run serves the Analyzer API until the process receives SIGTERM or SIGINT.
// It returns nil after a clean shutdown.
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	// Restore the default signal behavior after the first signal, so that
	// the second one terminates the process immediately.
	context.AfterFunc(ctx, stop)

	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	setLogLevel(cfg.logLevel)

	if err := database.Migrate(ctx, cfg.adminDatabaseURL); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	pool, err := pgxpool.New(ctx, cfg.appDatabaseURL)
	if err != nil {
		return fmt.Errorf("create database pool: %w", err)
	}
	// Not closed: Close waits for connections in use, which would block the
	// exit after a shutdown timeout. The process exits after run anyway.

	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}

	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	db := database.New(pool)
	// The first signal cancels ctx, which stops the analysis jobs at once,
	// also those started by requests still being served.
	jobRunner := job.NewRunner(ctx, job.Config{Database: db, MaxNumJobs: cfg.maxNumJobs})
	jobRunner.StartStaleAnalysisSweeper()

	server := &http.Server{
		Handler: api.NewHandler(api.Config{
			ArchiveDir: cfg.archiveDir,
			Database:   db,
			JobRunner:  jobRunner,
		}),
		ReadTimeout: readTimeout,
		// The default would log at info level, which cfg.logLevel may
		// filter out. The messages include panics in handlers.
		ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelError),
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	slog.Info("server started", "address", listener.Addr().String(), "max_num_jobs", cfg.maxNumJobs)

	select {
	case err = <-serveErr:
		err = fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		slog.Info("shutting down")
	}
	return errors.Join(err, shutdown(server, jobRunner))
}

// shutdown waits for the current requests and then the analysis jobs to
// finish. The order matters, because a request may start a job.
func shutdown(server *http.Server, jobRunner *job.Runner) error {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		return fmt.Errorf("shut down server: %w", err)
	}
	if err := jobRunner.Shutdown(ctx); err != nil {
		return fmt.Errorf("shut down analysis jobs: %w", err)
	}
	slog.Info("shutdown completed")
	return nil
}
