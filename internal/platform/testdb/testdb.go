package testdb

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/miliracle/my-social/internal/platform/postgres"
	"github.com/miliracle/my-social/internal/platform/redisx"
)

// These URLs use the local Compose PostgreSQL instance (make up).
// Tests use a separate database from the API.
const (
	adminURL = "postgres://admin:admin@localhost:5432/social?sslmode=disable&connect_timeout=5"
	testURL  = "postgres://admin:admin@localhost:5432/social_test?sslmode=disable&connect_timeout=5"
)

// New returns a migrated pool on social_test with empty application tables.
// Tests that share this database must run serially.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect to postgres (did you run make up?): %v", err)
	}
	defer admin.Close(ctx)

	_, err = admin.Exec(ctx, "CREATE DATABASE social_test")
	var pgErr *pgconn.PgError
	if err != nil && !(errors.As(err, &pgErr) && pgErr.Code == "42P04") { // duplicate_database
		t.Fatalf("create social_test: %v", err)
	}

	if err := postgres.Migrate(testURL); err != nil {
		t.Fatalf("migrate social_test: %v", err)
	}
	pool, err := postgres.Connect(ctx, testURL)
	if err != nil {
		t.Fatalf("connect to social_test: %v", err)
	}
	t.Cleanup(pool.Close)

	if _, err := pool.Exec(ctx, "TRUNCATE follows, posts, users RESTART IDENTITY"); err != nil {
		t.Fatalf("reset social_test: %v", err)
	}
	return pool
}

// Redis returns a client on database 1 of the Compose Redis, emptied. The API uses database 0.
func Redis(t *testing.T) *redis.Client {
	t.Helper()
	ctx := context.Background()
	rdb, err := redisx.Connect(ctx, "redis://localhost:6379/1")
	if err != nil {
		t.Fatalf("connect to redis (did you run make up?): %v", err)
	}
	t.Cleanup(func() { rdb.Close() })
	if err := rdb.FlushDB(ctx).Err(); err != nil {
		t.Fatalf("empty redis database 1: %v", err)
	}
	return rdb
}
