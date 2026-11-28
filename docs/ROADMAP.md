# Umzug von `fab` (Python) nach `heddle` (Go)

Regel: Ein Befehl gilt als übernommen, wenn `make conformance` für alle Tests
grün ist, die ihn als Prozess aufrufen. Bis dahin gibt heddle ihn – oder nur
die noch fehlenden Optionen – an die Python-CLI weiter.

Vertrag: `docs/contract/commands.json` (96 Befehle mit Argumenten) und
`docs/contract/schema.sql` (SQLite, Schema 4).

## Phase 0 – Gerüst ✅

- Weitergabe an die Python-CLI (`internal/fallback`), strenger Options-Parser:
  unbekannte Optionen, Abkürzungen und `-h` gehen an Python.
- Datenbankzugang (`internal/store`): nur Schema 4, keine Altdateien, sonst
  Weitergabe; `FAB_TEST_GUARD` wie in der Python-CLI.
- Nativ: `version` (heddle-eigene Version), `list` (Text, `--status`, `--tree`).
- Konformität: `scripts/conformance.sh` lässt die Python-Testsuite mit
  `FAB_BIN=bin/heddle` laufen.

## Phase 1 – Lesende Befehle

`list --json/--team`, `show`, `inbox`, `roster`, `fabric list`, `team list`,
`blueprint list`, `agents`, `prompt list/show`, `template list/show`, `repos`,
`repo show`, `runs`, `run show`, `flow list/runs`, `autopilot status/log`,
`alarm status`, `commands`, `stats`, `report`, `context`, `diff`.

Voraussetzung: Roster-Normalisierung (Teams, Fabrics, Blaupausen) und das
Index-Lesemodell (`index.entry`, Kosten, Liegezeiten) in Go.

## Phase 2 – Konfiguration schreiben

`team/fabric/blueprint/agent add|edit|rm`, `prompt set`, `template set`,
`settings set`, `repo add/set/test`, `knowledge …`. Jede Schreibung bumpt
`meta.rev`, schreibt ein `config`-Ereignis und baut die Lesemodelle neu.

## Phase 3 – Ticket-Lebenszyklus

`new`, `edit`, `status`, `assign`, `link`, `comment`, `attach`, `decide …`,
`lesson …`, `close`, `drop`, `reject`, `index`.

## Phase 4 – Laufzeit

`wake`, `dispatch`, `orchestrator`, `tick`, `autopilot start/stop/resume`,
`pause/resume`, `verify`, `run rerun`, `verdict`, `handover`, `accept`
(Git-Abläufe), `preview …`, `map`, `issue list`, `alarm ack`, `backup`.

Dazu die Nebenwirkungen jedes `fab`-Aufrufs: launchd-Wächter anlegen
(`_ensure_tick_agent`) und Tick-Alarm veröffentlichen (`_publish_tick_alarm`).
Erst danach kann heddle `fab` im Alltag ersetzen.

## Phase 5 – Ablösung

- Schema und Migration (`migrate`, Altdateien) in Go; Weitergabe entfernen.
- Mods rufen `heddle` statt `${appHome()}/fabric/fab`.
- Umgebungsvariablen `FAB_*` → `HEDDLE_*`, Datenordner nach
  `~/.local/share/heddle` (mit Umzug).
- Python-CLI aus `herdr-config` entfernen.
