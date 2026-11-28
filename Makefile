.PHONY: build test conformance contract

build:
	go build -o bin/heddle ./cmd/heddle

test:
	go vet ./...
	go test ./...

conformance:
	./scripts/conformance.sh

contract:
	./scripts/sync-contract.sh
