# Ep3: Debugging SQL with EXPLAIN

Files: `db/explain/feed.sql`, `make explain`

## Run it

```
make up && make seed        # seed once: 100,000 users
make explain                # random user
make explain U=42          # a specific user
```

It runs `db/explain/feed.sql` in psql (`-v user=42` fills `:user`) and prints only the `Scan` and `Execution` lines.
Want the whole plan: `docker compose exec -T postgres psql -U admin -d social -v user=42 < db/explain/feed.sql`

## The command

```sql
explain (analyze, costs off, timing off)
```

- `explain` shows the plan. `analyze` also **runs** the query and shows what really happened.
- `costs off` hides the planner's guesses. `timing off` hides per-step timing. We keep real row counts and the total `Execution Time`.
- `analyze` really executes. For `insert` / `update` / `delete`, wrap it in `begin; ... rollback;`.

## What the query does

```sql
from follows f
cross join lateral (
    select ... from posts
    where user_id = f.followee_id and id < <cursor>
    order by id desc
    limit 21
) p
```

For **each** person I follow, take their newest 21 posts, then merge and keep the newest 21.
Work is about `followees x 21` rows, no matter how many posts exist.
It relies on the index `posts_user_id_id_idx (user_id, id desc)`: one person's newest posts, already sorted.

## Read the plan

Read from the **most indented line up**. A child runs first and feeds its parent.

```
Bitmap Index Scan on follows_pkey              -> who do I follow
Bitmap Index Scan on posts_user_id_id_idx      -> each followee's newest posts (once per followee)
Index Scan using users_pkey on users           -> the author's handle
Sort -> Limit                                  -> newest 21 overall
```

Look at four things:

1. **Scan type per table.** Good: `Index Scan`, `Index Only Scan`, `Bitmap Index Scan`. Bad on a big table: `Seq Scan` (reads everything).
2. **`actual rows=` and `loops=`.** `loops` is how many times a node ran. Total work is about `rows x loops`.
   The posts scan should show `loops` equal to the number of followees.
3. **`never executed`.** The parent returned no rows, so the child never ran.
4. **`Execution Time`** at the bottom. This is the number to compare before and after a change.

Warning signs: a `Sort` over many rows, `Rows Removed by Filter` in the thousands, `rows x loops` far bigger than the rows you return.

## Debug loop

1. Use **realistic data**. I ran it on an empty database: every node said `rows=0` or `never executed`, so the 0.1 ms means nothing. Seed first.
2. `make explain`. Check the scans and the `Execution Time`.
3. Change **one** thing: an index, or the query.
4. Run again and compare. Run it a few times (the first run is cold) and for different users (many followees vs few).
5. Then test under load: `make load S=feed` (k6).

## Symptom -> fix

| Symptom | Try |
|---|---|
| `Seq Scan` on `posts` | an index that matches `where` + `order by`, like `(user_id, id desc)` |
| Big `Sort` | an index in the sort order, or `limit` per group (the lateral) |
| Huge `rows x loops` | put the `limit` inside the lateral, so each author is bounded |
| Large `Rows Removed by Filter` | move the filter column into the index |

## Where it fits now

Postgres is no longer the main path. Redis gives the ids, and Postgres looks posts up by primary key (`where id = any(...)`).
The lateral query still runs in `fromFollows`. `build` uses it, and `Page` falls back to it when Redis can't fill a page:
a cold timeline, a feed shorter than one page, or paging past Redis's 800 ids.
So it still has to be bounded.

## Remember

1. `explain analyze` = the plan plus what really happened.
2. Read bottom-up: scan type, `loops`, then `Execution Time`.
3. Empty tables tell you nothing. Seed first.
4. Change one thing, then compare `Execution Time`.
