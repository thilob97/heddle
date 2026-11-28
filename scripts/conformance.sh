#!/bin/sh
# Prüft heddle gegen die Testsuite der Python-CLI: Jeder Test, der `fab` als
# eigenen Prozess aufruft, läuft mit heddle. Was heddle nicht kann, gibt es an
# die Python-CLI des geprüften Checkouts weiter.
#   FAB_REPO  Checkout mit fabric/ (Standard: ~/.config/herdr-app)
#   HEDDLE_BIN Ausgabe des Builds (Standard: bin/heddle)
#   Argumente gehen an run_parallel.py (z. B. einzelne Testmodule).
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
repo=${FAB_REPO:-$HOME/.config/herdr-app}
bin=${HEDDLE_BIN:-$root/bin/heddle}
(cd "$root" && go build -o "$bin" ./cmd/heddle)
cd "$repo"
FAB_BIN="$bin" exec env -u FAB_HOME python3 fabric/tests/run_parallel.py "$@"
