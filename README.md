# Social

Social is a learning project for exploring Go by building the backend of a small Facebook-inspired social network. It uses Go’s `net/http` package and PostgreSQL to implement user sign-up, text posts, following, and a home feed. The feed is also a way to practice cursor pagination and measure how SQL queries perform as the social graph grows.

I’m using [this YouTube video](https://www.youtube.com/watch?v=FxtqnipBDFo) as a guide while building the project.

## Roadmap by commit

| Commit | Milestone | What it covers |
| --- | --- | --- |
| [`3cf706c`](https://github.com/miliracle/social/commit/3cf706caffe102c190bdd661b92018560b98aa66) | Users and posts | Set up a Go HTTP API backed by PostgreSQL, apply schema migrations, and add sign-up and text posts. |
| [`7490c47`](https://github.com/miliracle/social/commit/7490c47a07631c30aa511103919c5394d56d68d8) | Follows and home feed | Add follow and unfollow endpoints, cursor pagination for the feed, and PostgreSQL-backed integration tests. |
| [`30b3ced`](https://github.com/miliracle/social/commit/30b3ced2a220fd0d36ecd7cd62eb00adb4439841) | Feed performance | Limit the number of posts read per author and measure feed performance with seeded data, k6, and PostgreSQL query plans. |
| [`8c3d031`](https://github.com/miliracle/social/commit/8c3d031521df65740e7dfeb7e5345cffd63d9d03) | Redis for local development | Add Redis to Docker Compose and the Makefile, and update the k6 feed script, to prepare for a feed cache. |
| [`efe9cd2`](https://github.com/miliracle/social/commit/efe9cd266e6a0a64d7ed8ce9b12238e30c53e3f9) | Redis feed timelines | Fan new posts out to each follower's Redis timeline, build timelines from PostgreSQL on read, serve the feed from Redis post ids with a PostgreSQL fallback, and reset a timeline when the user follows or unfollows. |

## Run locally

You’ll need Go (see [go.mod](go.mod) for the required version), Make, and Docker with Compose.

```sh
make up
make run
```

`make up` starts PostgreSQL and waits for it to be ready. The API applies database migrations on startup and listens at `http://localhost:8081` by default. The Makefile supplies a local `DATABASE_URL` unless you set one yourself.

## Try the API

Open [requests/social.http](requests/social.http) in an editor with an HTTP request runner. Create two users, publish a post as the second user, then follow that user and fetch the first user’s feed. Sign-up returns the bearer token used by authenticated requests. To fetch another feed page, pass `next_cursor` as the `cursor` query parameter when `has_next` is true.

| Method and path | Purpose | Bearer token |
| --- | --- | --- |
| `POST /users` | Sign up with a handle | No |
| `POST /posts` | Publish a text post | Yes |
| `GET /users/{handle}/posts` | List a user’s posts | No |
| `POST /users/{handle}/follow` | Follow a user | Yes |
| `DELETE /users/{handle}/follow` | Unfollow a user | Yes |
| `GET /feed` | Read the paginated home feed | Yes |

## Test and explore

With PostgreSQL running, use `make test` to run the Go tests with the race detector. Feed integration tests use a separate `social_test` database.

With the API running against a disposable local database, `make seed` **replaces existing users, posts, and follows** with sample data for 100,000 users. Run `make load` to benchmark the feed with k6, or `make explain U=42` to inspect the PostgreSQL query plan for user 42’s feed.

Stop the API with Ctrl+C, then run `make down` to stop PostgreSQL and keep its data.
