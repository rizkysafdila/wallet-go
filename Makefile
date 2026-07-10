.PHONY: run test test-integration lint sqlc proto up down

run:
	go run ./cmd/server

test:
	go test -race -cover ./...

test-integration:
	@test -n "$(TEST_DATABASE_URL)" || (echo "TEST_DATABASE_URL not set" && exit 1)
	go test -race -count=1 -tags integration ./internal/repository/postgres/...

lint:
	golangci-lint run

sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@latest generate

proto:
	go run github.com/bufbuild/buf/cmd/buf@latest generate

up:
	docker compose up -d

down:
	docker compose down -v
