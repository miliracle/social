package timeline

import (
	"context"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// MAX is how many post ids one timeline keeps. Older ids are trimmed away.
// Anything older than that is read from Postgres instead.
const MAX = 800

// ttl is how long an untouched timeline lives in Redis before it expires.
// An expired timeline is simply rebuilt from Postgres the next time its owner reads it.
const ttl = 7 * 24 * time.Hour

// add puts a post into a timeline that exists. A reader without one gets none.
//
// Why a script: "add only if the timeline exists" is a check followed by a write.
// Redis runs a script as one uninterrupted step, so nothing can happen between
// the check and the write (for example, the timeline expiring right in between).
//
// Why not add to a missing timeline: ZADD on a missing key creates a new key
// holding only this one post. Page would then think the timeline is complete
// and the reader would see one post instead of their feed. If the timeline is
// missing, we skip it and let build() create the full one from Postgres on read.
//
// Inputs:  KEYS[1] = the timeline key, ARGV[1] = the post id, ARGV[2] = MAX.
// Returns: 0 when the timeline is missing (nothing written), otherwise the
// number of old entries trimmed. Push ignores the return value.
var add = redis.NewScript(`
-- 1. No timeline for this reader: do nothing.
if redis.call('EXISTS', KEYS[1]) == 0 then
	return 0
end
-- 2. Add the post. The post id is used as both the score and the member, so the
--    set stays sorted by id, and a bigger id means a newer post.
redis.call('ZADD', KEYS[1], ARGV[1], ARGV[1])
-- 3. Trim to the newest MAX posts. Ranks run from 0 (lowest score) upward.
--    Rank 0 is the marker (score 0) that build() adds, so we start at rank 1 to
--    never delete it. The end rank -ARGV[2] - 1 is the (MAX + 1)th newest entry.
--    Everything from rank 1 up to that entry is removed, which keeps exactly
--    the newest MAX posts plus the marker.
return redis.call('ZREMRANGEBYRANK', KEYS[1], 1, -ARGV[2] - 1)`)

type Store struct {
	db  *pgxpool.Pool
	rdb *redis.Client
}

func New(db *pgxpool.Pool, rdb *redis.Client) *Store {
	return &Store{db: db, rdb: rdb}
}

// Push adds a post to the timelines of the people who follow its author.
// This is the "fan-out on write": the work happens when a post is created, so
// reading a feed later only needs to read a ready-made list from Redis.
//
// Followers who have no timeline in Redis (never built, or expired) are skipped
// by the add script. They get a complete timeline from build() when they read.
func (s *Store) Push(ctx context.Context, author, post int64) error {
	// 1. Ask Postgres who follows the author.
	rows, err := s.db.Query(ctx, `select follower_id from follows where followee_id = $1`, author)
	if err != nil {
		return err
	}
	followers, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	// 2. Redis gets the script once. After that, the pipeline calls it by its hash.
	// Sending a short hash for every follower is much smaller than sending the
	// whole script text each time. Load runs on every Push, so the script is
	// always in Redis before the hashes are used (even after a Redis restart).
	if err := add.Load(ctx, s.rdb).Err(); err != nil {
		return err
	}
	// 3. Queue one add call per follower, then send them all in a single round
	// trip. Queueing does not run anything yet; Exec does.
	pipe := s.rdb.Pipeline()
	for _, id := range followers {
		add.EvalSha(ctx, pipe, []string{key(id)}, post, MAX)
	}
	_, err = pipe.Exec(ctx)
	return err
}

// Page returns up to n post ids below cursor from a reader's feed, newest first.
func (s *Store) Page(ctx context.Context, user, cursor int64, n int) ([]int64, error) {
	below := redis.ZRangeArgs{
		Key:     key(user),
		Start:   "(" + strconv.FormatInt(cursor, 10),
		Stop:    0,
		ByScore: true,
		Rev:     true,
		Count:   int64(n),
	}
	var ids []int64
	err := s.rdb.ZRangeArgs(ctx, below).ScanSlice(&ids)
	if err == nil && len(ids) == 0 {
		if err = s.build(ctx, user); err == nil {
			err = s.rdb.ZRangeArgs(ctx, below).ScanSlice(&ids)
		}
	}
	if err != nil {
		return nil, err
	}
	if len(ids) < n || ids[n-1] == 0 { // the timeline ends here: Postgres has the rest
		return s.fromFollows(ctx, user, cursor, n)
	}
	return ids, nil
}

// Drop forgets a reader's timeline. Their next read builds it again.
func (s *Store) Drop(ctx context.Context, user int64) error {
	return s.rdb.Del(ctx, key(user)).Err()
}

// key is the Redis sorted set holding a user's timeline of post ids.
func key(user int64) string {
	return "timeline:" + strconv.FormatInt(user, 10)
}

// build fills a reader's timeline from Postgres.
func (s *Store) build(ctx context.Context, user int64) error {
	// The marker goes in first. From here on the timeline exists, so new posts are pushed into it while we read Postgres.
	zs := []redis.Z{{Score: 0, Member: 0}}
	if err := s.rdb.ZAdd(ctx, key(user), zs...).Err(); err != nil {
		return err
	}
	ids, err := s.fromFollows(ctx, user, math.MaxInt64, MAX)
	if err != nil {
		return err
	}
	for _, id := range ids {
		zs = append(zs, redis.Z{Score: float64(id), Member: id})
	}
	pipe := s.rdb.Pipeline()
	pipe.ZAdd(ctx, key(user), zs...)
	pipe.Expire(ctx, key(user), ttl)
	_, err = pipe.Exec(ctx)
	return err
}

// fromFollows builds the page from the follows and posts tables, the source of truth.
func (s *Store) fromFollows(ctx context.Context, user, cursor int64, n int) ([]int64, error) {
	rows, err := s.db.Query(ctx, `
		select p.id
		from follows f
		cross join lateral (
			select id, user_id, body, created_at
			from posts
			where user_id = f.followee_id and id < $2
			order by id desc
			limit $3
		) p
		where f.follower_id = $1
		order by p.id desc
		limit $3`, user, cursor, n)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}
