#!/bin/sh
# Prüft heddle gegen die Abnahmesuite unter tests/acceptance. Die Suite ist
# aus der Python-Testsuite übernommen; jeder Test treibt ausschließlich die
# gebaute Binary. Die Python-Bibliotheken unter tests/acceptance/fabric/fablib
# sind eingefrorene Orakel zum Seeden und Nachlesen, keine Prüflinge.
#   HEDDLE_BIN       Ausgabe des Builds (Standard: bin/heddle bzw. .exe)
#   HEDDLE_TEST_JOBS Prozesse des Läufers (Standard: CPU-Zahl)
#   PYTHON           Python (Standard: python3, sonst python)
# Argumente gehen an run_parallel.py (z. B. einzelne Testmodule).
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)

# Windows: .exe-Endung, Git für Windows liefert sh und POSIX-Werkzeuge für die
# Pipeline-Skripte der Suite.
case "$(uname -s 2>/dev/null || echo unbekannt)" in
MINGW*|MSYS*|CYGWIN*)
	exe=.exe
	for dir in "/c/Program Files/Git/bin" "/c/Program Files/Git/usr/bin"; do
		if [ -d "$dir" ]; then
			PATH="$dir:$PATH"
		fi
	done
	;;
*)
	exe=
	;;
esac
export PATH

bin=${HEDDLE_BIN:-$root/bin/heddle$exe}
python=${PYTHON:-python3}
if ! command -v "$python" >/dev/null 2>&1; then
	python=python
fi

# Windows: Python dekodiert Unterprozess-Ausgaben sonst mit der Codepage
# (cp1252) statt UTF-8; heddle schreibt UTF-8.
export PYTHONUTF8=1
export PYTHONIOENCODING=utf-8

# Windows: Starter für die PATH-Hilfsprogramme der Suite. cmd.exe kann
# Argumente mit Zeilenumbrüchen nicht weitergeben; der Starter startet das
# Skript direkt und reicht die Argumente unverändert durch.
if [ -n "$exe" ]; then
	stub_exe=$root/bin/heddle-stub.exe
	(cd "$root" && go build -o "$stub_exe" ./tests/acceptance/fabric/stubcmd)
	export HEDDLE_STUB_EXE="$stub_exe"
	export HEDDLE_STUB_PYTHON="$(command -v "$python")"
fi

(cd "$root" && go build -o "$bin" ./cmd/heddle)
cd "$root"
exec env -u HEDDLE_HOME \
	HEDDLE_TEST_GUARD=1 \
	HEDDLE_BIN="$bin" \
	"$python" tests/acceptance/fabric/tests/run_parallel.py "$@"
