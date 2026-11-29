#!/bin/sh
# Schreibt den Vertrag der Python-CLI nach docs/contract/: Befehlskatalog
# (`fab commands --json`) und das SQLite-Schema einer frisch angelegten Ablage.
# Läuft gegen ein temporäres FAB_HOME, nie gegen echte Daten.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
repo=${FAB_REPO:-$HOME/.config/herdr-app}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export FAB_HOME="$tmp/data" HOME="$tmp/home" FAB_TICK_AUTOSTART=0
mkdir -p "$HOME"
python3 "$repo/fabric/fab" commands --json > "$root/docs/contract/commands.json"
python3 "$repo/fabric/fab" index > /dev/null
sqlite3 "$FAB_HOME/fabric.db" .schema > "$root/docs/contract/schema.sql"
# go:embed darf nicht aus docs/ lesen; der Katalog liegt deshalb als Kopie
# neben dem Code (TestCatalogMatchesContract prüft die Gleichheit).
cp "$root/docs/contract/commands.json" "$root/internal/contract/commands.json"
echo "docs/contract aktualisiert ($(python3 -c 'import json,sys;print(len(json.load(open(sys.argv[1]))))' "$root/docs/contract/commands.json") Befehle)"
# argparse-Baum (prog, Beschreibung, Aktionen, Unterbefehle) für die native
# Hilfe und die Fehlermeldungen.
python3 "$root/scripts/export-argparse.py" "$root/docs/contract/parser.json"
cp "$root/docs/contract/parser.json" "$root/internal/contract/parser.json"
echo "docs/contract/parser.json aktualisiert"
