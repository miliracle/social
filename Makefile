# Local development. The API reads DATABASE_URL from the environment.
DATABASE_URL ?= postgres://admin:admin@localhost:5432/social?sslmode=disable&connect_timeout=5
export DATABASE_URL

.PHONY: up down run test

up:
	docker compose up -d --wait

# Stop Postgres (the data stays in its volume)
down:
	docker compose down

# Build the API into bin/ and run it
run:
	go build -o bin/api ./cdm/api
	./bin/api

test:
	go test -race ./...
