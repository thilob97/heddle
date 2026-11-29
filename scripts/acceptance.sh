#!/bin/sh
# Prüft heddle gegen die Abnahmesuite unter tests/acceptance. Die Suite ist
# aus der Python-Testsuite übernommen; jeder Test treibt ausschließlich die
# gebaute Binary. Die Python-Bibliotheken unter tests/acceptance/fabric/fablib
# sind eingefrorene Orakel zum Seeden und Nachlesen, keine Prüflinge.
#   HEDDLE_BIN       Ausgabe des Builds (Standard: bin/heddle)
#   HEDDLE_FALLBACK  Pfad zur Python-CLI; Standard /nonexistent, damit ein
#                    fehlender heddle-Befehl auffällt statt still zu Python
#                    zu gehen. Ein gesetzter Wert wird unverändert benutzt.
#   FAB_TEST_JOBS    Prozesse des Läufers (Standard: CPU-Zahl)
# Argumente gehen an run_parallel.py (z. B. einzelne Testmodule).
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
bin=${HEDDLE_BIN:-$root/bin/heddle}
fallback=${HEDDLE_FALLBACK-/nonexistent}
(cd "$root" && go build -o "$bin" ./cmd/heddle)
cd "$root"
exec env -u FAB_HOME \
    FAB_TEST_GUARD=1 \
    HEDDLE_BIN="$bin" \
    HEDDLE_FALLBACK="$fallback" \
    python3 tests/acceptance/fabric/tests/run_parallel.py "$@"
