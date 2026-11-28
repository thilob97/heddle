.PHONY: build test conformance contract

build:
	go build -o bin/heddle ./cmd/heddle

test:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && false)
	go vet ./...
	go test ./...

conformance:
	./scripts/conformance.sh

contract:
	./scripts/sync-contract.sh
