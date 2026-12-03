.PHONY: check test test-integration test-ops build run

check:
	@test -z "$$(gofmt -l .)"
	go vet ./...
	go test ./...
	$(MAKE) test-ops

test:
	go test ./...

test-integration:
	go test -tags integration -count=1 -timeout 180s ./tests/integration

test-ops:
	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p '*_test.py'

build:
	mkdir -p bin
	go build -trimpath -o bin/homebase .

run:
	go run .
