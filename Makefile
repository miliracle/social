# Local development connection URLs.
DATABASE_URL ?= postgres://admin:admin@localhost:5432/social?sslmode=disable&connect_timeout=5
REDIS_URL ?= redis://localhost:6379/0
export DATABASE_URL REDIS_URL

.PHONY: up down run test seed load explain redis

up:
	docker compose up -d --wait

# Stop Postgres and Redis (the data stays in its volume)
down:
	docker compose down

# Build the API into bin/ and run it
run:
	go build -o bin/api ./cdm/api
	./bin/api

test:
	go test -race ./...

# Empty the database tables and seed a graph of 100,000 users.
seed:
	go run ./cdm/seed --users 100000 --seed 1

# Run a k6 script from load/ in Docker, for example make load S=feed.
S ?= feed
load:
	docker compose run --rm -e VUS -e READERS k6 run "/load/$(S).js"

# Show PostgreSQL scans and execution time for one user's feed.
U ?= $(shell awk 'BEGIN { srand(); print int(rand() * 100000) + 1 }')
explain:
	@user_id="$(U)" && \
		test -n "$$user_id" && \
		printf 'Feed for user %s\n' "$$user_id" && \
		plan=$$(docker compose exec -T postgres psql -U admin -d social -v ON_ERROR_STOP=1 -v user="$$user_id" < db/explain/feed.sql) && \
		printf '%s\n' "$$plan" | grep -E 'Scan|Execution'

# Run a Redis command in the container, for example make redis C="dbsize".
redis:
	@docker compose exec redis redis-cli $(C)
