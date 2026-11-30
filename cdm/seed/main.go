package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/miliracle/my-social/internal/platform/postgres"
)

func main() {
	users := flag.Int("users", 100_000, "how many users to create")
	seed := flag.Uint64("seed", 1, "controls the generated follows and posts")
	flag.Parse()

	if err := run(context.Background(), *users, *seed); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, users int, seed uint64) error {
	if users < 1000 {
		return errors.New("--users must be at least 1000")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is not set")
	}
	if err := postgres.Migrate(url); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return fmt.Errorf("connect to postgres: %w", err)
	}
	defer conn.Close(ctx)

	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin seed transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Reset the tables and their identities so the first user is always ID 1.
	if _, err := tx.Exec(ctx, "TRUNCATE users, posts, follows RESTART IDENTITY"); err != nil {
		return fmt.Errorf("reset seed tables: %w", err)
	}

	src := pgx.CopyFromSlice(users, func(i int) ([]any, error) {
		id := i + 1
		hash := sha256.Sum256(fmt.Appendf(nil, "seed-token-%d", id))
		return []any{fmt.Sprintf("user%d", id), hash[:]}, nil
	})
	if err := load(ctx, tx, "users", []string{"handle", "token_hash"}, src); err != nil {
		return err
	}
	if err := load(ctx, tx, "follows", []string{"follower_id", "followee_id"}, followRows(users, seed)); err != nil {
		return err
	}
	if err := load(ctx, tx, "posts", []string{"user_id", "body"}, postRows(users, seed)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit seed data: %w", err)
	}
	return nil
}

func followRows(users int, seed uint64) pgx.CopyFromSource {
	rng := rand.New(rand.NewPCG(seed, 0))
	popular := rand.NewZipf(rng, 1.2, 5, uint64(users-1))
	pick := func() int64 {
		if rng.IntN(5) == 0 {
			return int64(popular.Uint64()) + 1
		}
		return rng.Int64N(int64(users)) + 1
	}

	var follower int64
	var left int
	seen := make(map[int64]bool)
	return pgx.CopyFromFunc(func() ([]any, error) {
		if left == 0 {
			follower++
			if follower > int64(users) {
				return nil, nil
			}
			left = 10 + int(190*math.Pow(rng.Float64(), 4))
			clear(seen)
		}
		for {
			followee := pick()
			if followee != follower && !seen[followee] {
				seen[followee] = true
				left--
				return []any{follower, followee}, nil
			}
		}
	})
}

func postRows(users int, seed uint64) pgx.CopyFromSource {
	rng := rand.New(rand.NewPCG(seed, 1))
	var authorID int64
	var postNumber, postsForAuthor int
	return pgx.CopyFromFunc(func() ([]any, error) {
		if postNumber == postsForAuthor {
			authorID++
			if authorID > int64(users) {
				return nil, nil
			}
			postNumber = 0
			postsForAuthor = 1 + rng.IntN(5)
		}
		postNumber++
		return []any{authorID, fmt.Sprintf("Post %d by user%d", postNumber, authorID)}, nil
	})
}

// load copies rows into one table and reports the row count and duration.
func load(ctx context.Context, tx pgx.Tx, table string, cols []string, src pgx.CopyFromSource) error {
	start := time.Now()
	n, err := tx.CopyFrom(ctx, pgx.Identifier{table}, cols, src)
	if err != nil {
		return fmt.Errorf("copy %s: %w", table, err)
	}
	fmt.Printf("%-8s %9d rows  %5.1fs\n", table, n, time.Since(start).Seconds())
	return nil
}
