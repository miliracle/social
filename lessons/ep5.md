# Ep5: Redis Lua script (`add` in `Push`)

Code: `internal/timeline/timeline.go`

## The rule

**A timeline that exists is complete.** `Push` may add to one, never create one.
A missing timeline is fine: the next read runs `build` and creates the full one from Postgres.

## Why

`ZADD` on a missing key creates it with one post.
Dave's timeline expired, Alice posts, Dave now has a 1-post timeline that looks complete. He sees one post.

## Why a script

"Add only if it exists" is check, then write. Two separate commands leave a gap:

```
Push:    EXISTS timeline:carol -> 1
Follow:  DEL timeline:carol            (Drop)
Push:    ZADD timeline:carol 50        -> one-post timeline again
```

A Lua script runs as one step. Nothing runs between the check and the write.

## The script

```lua
if redis.call('EXISTS', KEYS[1]) == 0 then return 0 end                 -- no timeline: skip
redis.call('ZADD', KEYS[1], ARGV[1], ARGV[1])                           -- add post (score = member = id)
return redis.call('ZREMRANGEBYRANK', KEYS[1], 1, -ARGV[2] - 1)          -- keep newest MAX
```

- `KEYS[1]` = timeline key, `ARGV[1]` = post id, `ARGV[2]` = MAX (800).
- The trim starts at rank **1**, not 0, so the marker (member `0`, rank 0) is never deleted.

```
MAX = 3, after adding 9:   0 5 6 7 8 9   ->   0 7 8 9    (newest 3 + marker)
```

## From Go

```go
add.Load(ctx, s.rdb)                                        // send the script to Redis once
add.EvalSha(ctx, pipe, []string{key(id)}, post, MAX)        // per follower: send only the hash
pipe.Exec(ctx)                                              // one round trip for all followers
```

- `Load` runs on every `Push`, so the hash is always known (Redis forgets scripts on restart).
- `Run` can't be used in a pipeline.

## Is it an anti-pattern?

No. Check-then-write is what scripts are for. Keep it tiny: no business logic, no loops over big data.

## Alternatives

| Approach | No Lua | Fast with many followers | Skips inactive users |
|---|---|---|---|
| Lua script (ours) | | yes | yes |
| Redis Functions (Redis 7+) | | yes | yes |
| `WATCH` / `MULTI` | yes | no | yes |
| "marker exists = built", `Push` writes everywhere | yes | yes | no |

## Tests

- `TestTimelineBuiltOnRead`: `Push` skips a missing timeline, adds to an existing one.
- `TestFeedPastTimelineCap`: after the trim there are 800 posts plus the marker.

## Remember

1. `ZADD` creates missing keys. That is the bug.
2. Check + write must be one step. Script = one step.
3. Trim from rank 1 to keep the marker.
