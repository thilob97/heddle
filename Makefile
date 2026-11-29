.PHONY: build test conformance acceptance contract install

PREFIX ?= $(HOME)/.local
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo unbekannt)
PACKAGE := github.com/thilob97/heddle/internal/cli
LDFLAGS := -X $(PACKAGE).buildVersion=$(VERSION)

build:
	go build -o bin/heddle ./cmd/heddle

# Installiert heddle als reguläre Datei (temp + rename) unter
# $(PREFIX)/bin/heddle. Ein `-dirty`-Stand wird nur mit FORCE=1 installiert.
install:
	@case "$(VERSION)" in *-dirty) \
		if [ "$$FORCE" != "1" ]; then \
			echo "make install: $(VERSION) ist ein schmutziger Stand; FORCE=1 erzwingt." >&2; \
			exit 1; \
		fi;; \
	esac
	@mkdir -p "$(PREFIX)/bin"
	@tmp="$(PREFIX)/bin/.heddle.$$$$.tmp"; \
	trap 'rm -f "$$tmp"' EXIT HUP INT TERM; \
	go build -ldflags '$(LDFLAGS)' -o "$$tmp" ./cmd/heddle && \
	chmod 0755 "$$tmp" && \
	mv -f "$$tmp" "$(PREFIX)/bin/heddle"
	@echo "installiert: $(PREFIX)/bin/heddle ($(VERSION))"

test:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && false)
	go vet ./...
	go test ./...

conformance:
	./scripts/conformance.sh

acceptance:
	./scripts/acceptance.sh

contract:
	./scripts/sync-contract.sh
