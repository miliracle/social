# AGENTS.md

## Project layout

- `cdm/api/main.go` is the Go API entry point. It reads configuration, connects to PostgreSQL, applies migrations, and starts the HTTP server.
- `internal/platform/postgres/` contains the connection pool and migration setup.
- `db/migrations/` contains paired SQL migrations embedded by `db/migrations.go`.
- `docker-compose.yml` runs PostgreSQL for local development. The `Makefile` defines the development commands.

## Local development

- Run `make up` to start PostgreSQL and wait for its health check.
- Run `make run` to build and start the API. The API defaults to port `8081`. The Makefile supplies a local `DATABASE_URL` unless one is already set.
- Run `docker compose exec postgres psql -U admin -d social -c '\dt'` to list tables after the API applies migrations.
- Run `make down` to stop PostgreSQL and keep its data. Get explicit approval before deleting the database volume.

## Making changes

- Format changed Go files with `gofmt` and run `make test` (`go test -race ./...`).
- Use the next migration version for schema changes and add both `.up.sql` and `.down.sql` files. Preserve migrations that may already have been applied.
- Keep the Makefile's default database connection settings aligned with Docker Compose. Existing PostgreSQL volumes retain their initialized users and passwords.
