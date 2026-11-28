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

- OS-Fehler beim Anlegen von Ordnern tragen Go-Text statt Pythons
  `[Errno …]`-Form (bisher nicht reproduzierbar ausgelöst).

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
- [x] `repo add/set`, `knowledge list|add|note|rm` (Git-Commits `chore(fabric)`
  wie Python); `repo test` bleibt bei der Python-CLI, braucht `pipeline.run`
  aus Phase 4

Bewusst weitergegeben: JSON-Syntaxfehler in `--argv-json`/`--members-json`
(Pythons `JSONDecodeError`-Text), fehlende Pflichtoptionen (argparse-Wortlaut),
unlesbare `--brief-file`, kaputtes Roster-JSON.

## Phase 3 – Ticket-Lebenszyklus

Nativ, solange niemand geweckt, keine Session gestartet und kein Projekt-Repo
beschrieben wird:

- [x] `new --no-wake` (mit `--template`, `--parent`, `--repo`; ohne `--issue`)
- [x] `edit`, `status`, `assign`, `attach`
- [x] `link` (außer `--remove`, wenn danach keine Blockade bleibt → Autostart)
- [x] `comment` (mit Erwähnungen: weckt wie Python)
- [x] `decide propose` (Agent), `decide reject|list`, `lesson propose|discard`

- [x] `new` mit Wecken und `--issue`, `reject`
- [x] `link --remove` mit Autostart, `decide propose --from mensch`,
  `decide/lesson confirm` (schreiben und committen `.fabric/*.md`), `close`,
  `drop`

Phase 3 ist vollständig.

## Phase 4 – Laufzeit

Übernommen:

- [x] `wake`, `orchestrator start|stop|restart|status` (Client für `hc` und
  `herdr-app` in `internal/hc`, Wecken in `internal/wake`)
- [x] `verify` (inkl. Hintergrundlauf: heddle startet sich als
  `_verify-worker` selbst), `run rerun`, `repo test`
- [x] `verdict` und `handover`, solange niemand geweckt wird (grüner
  Merge-Stand)

- [x] `verdict`/`handover` mit Wecken (Merge-Konflikt, roter Merge-Stand)
- [x] `dispatch`, `accept` (lokal und PR, `--pr-only`, wiederaufnehmbar),
  `issue list`, `map`
- [x] `pause`/`resume`, `autopilot start|stop|resume`, `alarm ack`, `backup`,
  `tick --install|--uninstall`
- [x] Nebenwirkungen jedes Aufrufs (launchd-Wächter anlegen, Wächter-Alarm
  veröffentlichen) schreibt heddle selbst; die Plist zeigt bis Phase 5 weiter
  auf die Python-CLI.

Offen:

- [ ] `tick` (der Lauf selbst: Regeln, Stillstand, Sessions, Autostart)
- [ ] `preview start|shot|stop` als Befehl (eigenes Demo-Home/Core, Seeding,
  Screenshot); `accept`/`close`/`drop` nutzen die native Vorschau-Abschaltung
- [ ] `autopilot run` (die Schleife selbst), `migrate`

Technische Schuld: Git-Helfer doppelt in `internal/cli` und `internal/gitflow`
(→ ein `gitx`-Paket zusammen mit `internal/reports`).

Erst wenn `tick` und `autopilot run` nativ sind, kann heddle `fab` im Alltag
ersetzen.

## Phase 5 – Ablösung

- Schema und Migration (`migrate`, Altdateien) in Go; Weitergabe entfernen.
- Mods rufen `heddle` statt `${appHome()}/fabric/fab`.
- Umgebungsvariablen `FAB_*` → `HEDDLE_*`, Datenordner nach
  `~/.local/share/heddle` (mit Umzug).
- Python-CLI aus `herdr-config` entfernen.
