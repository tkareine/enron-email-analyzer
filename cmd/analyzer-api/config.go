package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"strconv"
)

// config is the configuration of the process, read from the environment.
type config struct {
	port             uint16
	archiveDir       string
	adminDatabaseURL string
	appDatabaseURL   string
	maxNumJobs       int
	logLevel         slog.Level
}

// loadConfig reads the configuration from environment variables. The
// returned error reports all invalid variables at once.
func loadConfig() (config, error) {
	var errs []error
	required := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
		return value
	}

	cfg := config{
		archiveDir:       required("ANALYZER_API_ARCHIVE_DIR"),
		adminDatabaseURL: required("ANALYZER_API_ADMIN_DATABASE_URL"),
		appDatabaseURL:   required("ANALYZER_API_APP_DATABASE_URL"),
		maxNumJobs:       runtime.GOMAXPROCS(0),
		logLevel:         slog.LevelInfo,
	}

	if value := required("ANALYZER_API_PORT"); value != "" {
		port, err := strconv.ParseUint(value, 10, 16)
		if err != nil || port == 0 {
			errs = append(errs, errors.New("ANALYZER_API_PORT must be an integer between 1 and 65535"))
		}
		cfg.port = uint16(port)
	}

	if value := os.Getenv("ANALYZER_API_MAX_NUM_JOBS"); value != "" {
		maxNumJobs, err := strconv.Atoi(value)
		if err != nil || maxNumJobs < 1 {
			errs = append(errs, errors.New("ANALYZER_API_MAX_NUM_JOBS must be a positive integer"))
		}
		cfg.maxNumJobs = maxNumJobs
	}

	if value := os.Getenv("ANALYZER_API_LOG_LEVEL"); value != "" {
		if err := cfg.logLevel.UnmarshalText([]byte(value)); err != nil {
			errs = append(errs, errors.New("ANALYZER_API_LOG_LEVEL must be one of DEBUG, INFO, WARN, or ERROR"))
		}
	}

	if cfg.archiveDir != "" {
		if info, err := os.Stat(cfg.archiveDir); err != nil {
			errs = append(errs, fmt.Errorf("ANALYZER_API_ARCHIVE_DIR: %w", err))
		} else if !info.IsDir() {
			errs = append(errs, errors.New("ANALYZER_API_ARCHIVE_DIR must be a directory"))
		}
	}

	return cfg, errors.Join(errs...)
}
