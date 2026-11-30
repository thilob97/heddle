# Umzug von `fab` (Python) nach `heddle` (Go)

Abgeschlossen. Maßstab ist `make test` und `make acceptance`; eine Weitergabe
an die Python-CLI gibt es nicht mehr. heddle ist Eigentümer seines Verhaltens.

Vertrag: `docs/contract/commands.json` (96 Befehle mit Argumenten),
`docs/contract/parser.json` (Kommandobaum) und `docs/contract/schema.sql`
(SQLite, Schema 5). Erzeugt `make contract` aus heddle selbst.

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

Inzwischen ebenfalls nativ: Bedienfehler-Wortlaut, unlesbare `--brief-file`,
`JSONDecodeError`-Text für `--argv-json`/`--members-json`.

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
  veröffentlichen) schreibt heddle selbst.

- [x] `tick` (Regeln 1–6, Stillstand, Sessions, Orchestrator-Fristen,
  Workflows in derselben Transaktion, `--dry-run`)
- [x] `flow add|edit|rm|run|pause|resume|cancel` samt Workflow-Engine
- [x] `autopilot run --until …` (die Schleife), `preview start|shot|stop`
- [x] `migrate`, Altdatei-Übernahme und Schema-Aufbau: heddle legt eine
  fehlende oder alte Ablage selbst an

Phase 4 ist vollständig: Jeder Befehl des Vertrags läuft nativ.

Technische Schuld: Git-Helfer doppelt in `internal/cli` und `internal/gitflow`
(→ ein `gitx`-Paket zusammen mit `internal/reports`).

Weiter an die Python-CLI gehen nur noch `version` und seltene Sonderfälle
(einzelne JSON-Syntaxfehlerklassen, kaputtes Roster-JSON in der Datenbank,
einige `nargs="+"`-Formen mit abgekürzten Optionen).

## Phase 5 – Ablösung

- [x] Eigener Kommandoparser (`internal/cliparse`: Hilfe, Aufrufzeile,
  Bedienfehler, Terminalbreite; Vertrag `docs/contract/parser.json`). Keine
  Optionsabkürzungen, deutsche Hilfe und deutsche Fehler mit Exit 2.
- [x] Eigene Abnahmesuite `tests/acceptance/` (`make acceptance`): die
  CLI-Tests der Python-Suite, immer gegen `bin/heddle`, ohne Weitergabe;
  `fablib` nur noch als eingefrorenes Orakel zum Seeden. Reine
  Python-In-Process-Tests sind entfallen (siehe `tests/acceptance/README.md`).
- [x] Weitergabe (`internal/fallback`) entfernt; `version` nativ.
- [x] Stufe 1: heddle ist sein eigenes Programm. launchd-Plist,
  `autopilot start` und Workflow-`fab`-Aktionen zeigen auf das laufende
  heddle (`internal/selfpath`); Wächter-Autostart nur aus dem installierten
  heddle (`~/.local/bin/heddle`), nie aus Entwicklungs-Builds.
  `make install` legt einen sauberen, versionierten Build nach
  `~/.local/bin/heddle`.
- [x] Unteraufrufe gehen an das laufende heddle (`internal/selfpath`), nicht
  mehr über PATH `fab`.
- [x] Mods rufen `${home()}/.local/bin/heddle`.
- [x] Umgebungsvariablen `HEDDLE_*`, Datenordner `~/.local/share/heddle`,
  Datenbank `heddle.db`, launchd `dev.heddle.tick`, Akteur und
  Sessionnamen/Labels `heddle`.
- [x] Schema 5: Akteur `fab` → `heddle`, Workflow-Aktion `fab` → `heddle`,
  Anhangspfade absolut, Lesemodelle neu; `heddle migrate` und automatisch
  beim Öffnen. Eine alte `fabric.db` im Datenordner wird übernommen.
- [x] `docs/contract/` wird von heddle selbst erzeugt (`make contract`).
- [x] Python-CLI aus `herdr-config` entfernt; Mods, Doku und Prompts dort
  sprechen heddle. Live umgezogen am 2026-11-29 (v0.2.1): Daten nach
  `~/.local/share/heddle`, Schema 5, Anhang-Cache
  `~/.config/herdr-app/data/heddle-cache`, Alias `fab` entfernt.

Phase 5 ist abgeschlossen.

## Phase 6 – Verteilung

- [x] Releases: Tag `v*` → GitHub-Workflow baut mit `make dist`
  (`scripts/dist.sh`) vier reproduzierbare Archive (macOS/Linux ×
  amd64/arm64, ohne CGO) plus `checksums.txt` und veröffentlicht sie; danach
  installiert eine Matrix (Ubuntu, macOS) das Release zur Probe.
- [x] `install.sh`: System/Architektur erkennen, das Release-Archiv mit
  `curl` von GitHub laden, SHA-256 prüfen, atomar nach
  `~/.local/bin/heddle`, Wächter einrichten; `--version`, `--dir`,
  `--from-dir` (offline), `--no-watcher`, `--uninstall`. Erneut ausführen =
  Update.
- [x] Wächter unter Linux: systemd-User-Timer (`internal/ops/systemd.go`)
  hinter derselben Schnittstelle wie launchd; Pause/Resume, Autostart und
  Alarm plattformneutral.
- [x] Abnahmesuite läuft auch unter Linux (CI-Job `acceptance-linux`).
- [x] Konfigurationsdatei `~/.config/heddle/config.toml` (`HEDDLE_CONFIG`,
  `XDG_CONFIG_HOME`) für alle Betriebs-Variablen; `HEDDLE_*` hat Vorrang.
  `heddle config path|show|init` (`internal/envconfig`).
- [x] `.deb`/`.rpm` (nfpm) für amd64/arm64 in jedem Release, Programm unter
  `/usr/bin/heddle`.
- [x] Homebrew-Tap `thilob97/homebrew-heddle` (öffentlich); der
  Release-Workflow schreibt die Formel per Deploy-Key fort.
- [x] Fester Programmpfad für den Wächter (Homebrew: `opt/heddle/bin/heddle`
  statt Cellar-Version); Autostart aus `~/.local/bin`, Homebrew und
  `/usr/bin`.
- [x] Windows (amd64/arm64): Dateisperre über `LockFileEx`, Prozesse über
  `internal/proc`, Wächter über die Aufgabenplanung (`schtasks`, startet
  `heddlew.exe` ohne Konsolenfenster), Daten `%LOCALAPPDATA%\heddle`,
  Konfiguration `%APPDATA%\heddle\config.toml`. Installer `install.ps1`.
  Abnahmesuite läuft auf Windows (CI `acceptance-windows`); die Vorschau ist
  unter Windows nicht unterstützt.
