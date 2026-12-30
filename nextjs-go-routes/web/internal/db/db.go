// Package db holds the connection pool that the Go routes share. It must do the
// same as ../../lib/db.ts.
package db

import (
	"context"
	"os"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

const maxConnections = 10

// Pool connects on first use, because next build also runs without a database.
var Pool = sync.OnceValues(func() (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return nil, err
	}
	config.MaxConns = maxConnections
	return pgxpool.NewWithConfig(context.Background(), config)
})
