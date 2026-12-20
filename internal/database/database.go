// Package database implements Postgres queries and embedded migrations.
package database

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotImplemented is returned by stubs.
var ErrNotImplemented = errors.New("not implemented")

// Database runs the queries of the Analyzer API.
type Database struct {
	pool *pgxpool.Pool
}

// New returns a Database using pool, connected as the analyzerapp user.
func New(pool *pgxpool.Pool) *Database {
	return &Database{pool: pool}
}

// Migrate applies the embedded database migrations, connecting with
// adminURL as the analyzeradmin user.
func Migrate(ctx context.Context, adminURL string) error {
	return ErrNotImplemented
}
