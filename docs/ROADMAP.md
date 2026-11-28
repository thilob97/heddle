# Umzug von `fab` (Python) nach `heddle` (Go)

Regel: Ein Befehl gilt als übernommen, wenn `make conformance` für die ganze
Suite grün ist und die Ausgabe gegen die echte Ablage byte-gleich zu `fab`
ist. Bis dahin gibt heddle ihn – oder nur die noch fehlenden Optionen – an die
Python-CLI weiter.

Vertrag: `docs/contract/commands.json` (96 Befehle mit Argumenten) und
`docs/contract/schema.sql` (SQLite, Schema 4).

## Phase 0 – Gerüst ✅

- Weitergabe an die Python-CLI (`internal/fallback`), strenger Options-Parser:
  unbekannte Optionen, Abkürzungen, `-h` und ein abschließendes `--` gehen an
  Python.
- Datenbankzugang (`internal/store`): nur Schema 4, keine Altdateien, sonst
  Weitergabe; `FAB_TEST_GUARD` wie in der Python-CLI.
- Nebenwirkungen jedes `fab`-Aufrufs (`internal/hooks`): Steht launchd-Wächter
  oder Wächter-Alarm an, übernimmt Python den ganzen Aufruf.
- `--version` meldet heddle; `version` bleibt Vertrag der Python-CLI.
- Konformität: `scripts/conformance.sh` lässt die Python-Testsuite mit
  `FAB_BIN=bin/heddle` laufen.

## Phase 1 – Lesende Befehle

Übernommen:

- [x] `list` (Text, `--status`, `--tree`, `--json`)
- [x] `show` (Text, `--json`) – Kosten aus omp-/Claude-Logs, Liegezeiten
- [x] `inbox` (Text, `--json`)
- [x] `runs`, `run show`
- [x] `autopilot status`, `autopilot log`, `alarm status`
- [x] `roster`, `agents`
- [x] `fabric list`, `team list`, `blueprint list`
- [x] `prompt list/show`, `template list/show`

- [x] `list --team`, `inbox --team`
- [x] `repos` (`--add`), `repo show`, `flow list/runs`, `commands`
- [x] `stats`, `report`, `context`, `diff`

Phase 1 ist vollständig. Dazu schon nativ: `index` (Lesemodell `index` und
`meta.rev`, gleiche Schreibsperre wie Python: `flock` auf `<FAB_HOME>/lock`).

Technische Schulden aus Phase 1:

- `internal/reports` bündelt Git-, Repo-, Kontext- und Auswertungslogik; ein
  eigenes `gitx` lohnt, sobald die Git-Abläufe aus Phase 4 dazukommen.

- Zwei Fehler-Adapter (`asUserError`, `rosterUserError`) → einer.
- Prüfung „Altdatei-Import steht an“ (`roster.LegacyImportPending`) zentral in
  `store.Open`.

## Phase 2 – Konfiguration schreiben

Jede Schreibung bumpt `meta.rev`, schreibt ein `config`-Ereignis, baut die
Lesemodelle neu und legt wie Python das tägliche Backup an.

- [x] `team/fabric/blueprint/agent add|edit|rm` (inkl. Sperren durch laufende
  Orchestratoren/Sessions über `hc ls --json`)
- [x] `prompt set`, `template set`, `settings set`
- [ ] `repo add/set/test`, `knowledge …`

Bewusst weitergegeben: JSON-Syntaxfehler in `--argv-json`/`--members-json`
(Pythons `JSONDecodeError`-Text), fehlende Pflichtoptionen (argparse-Wortlaut),
unlesbare `--brief-file`, kaputtes Roster-JSON.

## Phase 3 – Ticket-Lebenszyklus

`new`, `edit`, `status`, `assign`, `link`, `comment`, `attach`, `decide …`,
`lesson …`, `close`, `drop`, `reject`. Schreibprimitive (Sperre, Transaktion,
`read_models`, `meta.rev`) liegen in `internal/store/{lock,write}.go`.

## Phase 4 – Laufzeit

`wake`, `dispatch`, `orchestrator`, `tick`, `autopilot start/stop/resume`,
`pause/resume`, `verify`, `run rerun`, `verdict`, `handover`, `accept`
(Git-Abläufe), `preview …`, `map`, `issue list`, `alarm ack`, `backup`.

Dazu die Nebenwirkungen jedes Aufrufs selbst schreiben: launchd-Wächter
anlegen und Wächter-Alarm veröffentlichen. Erst danach kann heddle `fab` im
Alltag ersetzen.

## Phase 5 – Ablösung

- Schema und Migration (`migrate`, Altdateien) in Go; Weitergabe entfernen.
- Mods rufen `heddle` statt `${appHome()}/fabric/fab`.
- Umgebungsvariablen `FAB_*` → `HEDDLE_*`, Datenordner nach
  `~/.local/share/heddle` (mit Umzug).
- Python-CLI aus `herdr-config` entfernen.
