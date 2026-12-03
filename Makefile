.PHONY: check test test-postgres test-integration test-ops build run db-up

check:
	@test -z "$$(gofmt -l .)"
	go vet ./...
	go test ./...
	$(MAKE) test-ops

test:
	go test ./...

test-postgres:
	@test -n "$(TEST_DATABASE_URL)" || (echo 'Set TEST_DATABASE_URL to a dedicated PostgreSQL test database.' >&2; exit 1)
	go test -count=1 ./...

test-integration:
	@test -n "$(TEST_DATABASE_URL)" || (echo 'Set TEST_DATABASE_URL to a dedicated PostgreSQL test database.' >&2; exit 1)
	go test -tags integration -count=1 -timeout 90s ./tests/integration

test-ops:
	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p '*_test.py'

build:
	mkdir -p bin
	go build -trimpath -o bin/homebase .

run:
	go run .

db-up:
	docker compose up -d db
