.PHONY: build test acceptance contract install dist demo

PREFIX ?= $(HOME)/.local
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo unbekannt)
DATE := $(shell git log -1 --format=%cs 2>/dev/null || echo unbekannt)
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo ohne-Git)
PACKAGE := github.com/thilob97/heddle/internal/cli
LDFLAGS := -X $(PACKAGE).buildVersion=$(VERSION) -X $(PACKAGE).buildDate=$(DATE) -X $(PACKAGE).buildCommit=$(COMMIT)

build:
	go build -o bin/heddle ./cmd/heddle

# Screenshots und Videos aus docs/tapes/ mit VHS im Docker-Container.
# Legt die Demo-Ablage temporär unter .demo/ an; die echten Daten bleiben unberührt.
demo:
	./scripts/demo.sh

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

# Baut die Release-Artefakte (darwin/linux/windows × amd64/arm64 als tar.gz
# bzw. zip, dazu deb/rpm für Linux) nach dist/ und schreibt
# dist/checksums.txt. Verlangt einen exakt getaggten, sauberen Stand; FORCE=1
# erzwingt, DIST_VERSION=<tag> setzt die Version (nur mit FORCE=1).
dist:
	@DIST_VERSION="$(DIST_VERSION)" FORCE="$(FORCE)" ./scripts/dist.sh

# Unit-Tests aller Pakete außer der Abnahmesuite.
test:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && false)
	go vet ./...
	@tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	HEDDLE_CONFIG="$$tmp/config.toml" XDG_CONFIG_HOME="$$tmp/xdg" \
	go test $$(go list ./... | grep -v /tests/acceptance)

# Abnahmesuite: baut heddle und prüft es von außen (tests/acceptance).
acceptance:
	go test -count=1 -timeout 45m ./tests/acceptance/

# Schreibt den Vertrag aus heddle selbst: Befehlskatalog, Kommandobaum und
# das Schema einer frischen Ablage. Der Baum in internal/contract/parser.json
# ist die Quelle; docs/contract/ ist die veröffentlichte Kopie.
contract: build
	@mkdir -p docs/contract
	bin/heddle commands --json > docs/contract/commands.json
	cp docs/contract/commands.json internal/contract/commands.json
	go run ./cmd/contract docs/contract
