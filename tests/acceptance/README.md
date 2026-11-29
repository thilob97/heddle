# Abnahmesuite

Diese Suite stammt aus der Python-CLI (`~/.config/herdr-app/fabric/tests`) und
prüft nur noch `heddle`. Jeder Test startet `$HEDDLE_BIN`; die Python-CLI kommt
im Testpfad nicht mehr vor.

```
tests/acceptance/
├── README.md
└── fabric/
    ├── fablib/          eingefrorenes Orakel: Fixtures seeden, DB nachlesen
    ├── flows/*.json     Beispiel-Workflows (test_flow_examples)
    └── tests/
        ├── support.py   HEDDLE_BIN, hc-/herdr-app-Stubs, FabricCase
        ├── run_parallel.py
        └── test_*.py
```

Aufruf: `make acceptance` oder `./scripts/acceptance.sh [Testdatei …]`.
Das Skript baut `bin/heddle`, setzt `HEDDLE_BIN` und lässt
`HEDDLE_FALLBACK=/nonexistent` stehen, damit ein fehlender Befehl auffällt.
Ein bereits gesetztes `HEDDLE_FALLBACK` gilt (vorübergehende Ausnahme).
Jede Testdatei läuft in eigenem `HOME`, `FAB_HOME` und `TMPDIR`; `FAB_TEST_GUARD=1`
ist scharf. Importe (`fabric.fablib`, `fabric.tests.support`) funktionieren über
`PYTHONPATH=tests/acceptance`, das `run_parallel.py` setzt.

## Einordnung

Von 773 Tests der Python-Suite sind 551 übernommen. Jeder Test wurde eingeteilt:

| Klasse | Bedeutung | Tests |
|---|---|---|
| a | treibt die CLI, unverändert übernommen | 549 |
| b | ruft nur `fablib` in-process und prüft damit Python | 224 |
| c | gemischt: Datei hat CLI- und In-process-Tests; CLI-Teile bleiben | 15 Dateien |

Von den 224 b-Tests sind 222 gelöscht, 1 umgebaut (`repos`-Dedupe über die
CLI) und 1 ersetzt (`commands --json` statt Python-Argparse-Katalog).
Gemischt sind: test_alarm, test_autopilot, test_cli, test_config,
test_context, test_decisions, test_flow_examples, test_gitflow, test_preview,
test_sessions, test_sqlite, test_store, test_templates, test_tick,
test_verify_queue. Fünf Dateien waren vollständig in-process und entfielen:
test_analytics, test_costs, test_pipeline, test_run_parallel, test_teams.

## Gelöschte Tests (222)

Grund ist jeweils derselbe: Der Test ruft das eingefrorene Python-Orakel auf
und würde nach dem Löschen der Python-CLI nur noch sich selbst prüfen. Die
CLI-Seite derselben Funktion decken die verbliebenen Tests ab.

| Datei | weg | Grund / CLI-Ersatz |
|---|---:|---|
| test_alarm.py | 10 | Alarm-/Inbox-Modell in-process; `alarm`/`inbox` in den CLI-Tests |
| test_analytics.py | 8 | `analytics`-Unit; `report` in test_fabrics, `stats` in test_costs_cli |
| test_autopilot.py | 41 | Autopilot-Engine (start/stop/quote/accept) in-process |
| test_cli.py | 2 | Python-Argparse-Katalog und -Parser; ersetzt durch `commands --json` |
| test_config.py | 12 | `config.add_*`/`edit_*` in-process; CLI-Team-Tests bleiben |
| test_context.py | 16 | Prompt-Kontext-Bausteine in-process |
| test_costs.py | 7 | Kosten-/Wartezeiten-Unit; `stats` und `show` über die CLI |
| test_decisions.py | 1 | Prompt-Datenlage in-process |
| test_flow_examples.py | 4 | Beispiel-JSON/Kommando direkt; `flow add`/`run --dry` bleiben |
| test_gitflow.py | 1 | Worktree-Aufräumen in-process |
| test_pipeline.py | 22 | `pipeline.run` in-process; `verify`-CLI in test_verify_*/test_gitflow |
| test_preview.py | 11 | Prozessverwaltung in-process; Vorschau-CLI bleibt |
| test_routing.py | 2 | `hc`-Namenshelfer in-process |
| test_run_parallel.py | 8 | prüft den Testläufer selbst, nicht heddle |
| test_sessions.py | 3 | Kürzungsformatierung in-process |
| test_sqlite.py | 5 | Schema-/Store-Interna und Quelltextprüfung |
| test_store.py | 5 | Store-API (Sperre, Zähler, Uhr) in-process |
| test_teams.py | 49 | Teams-/Blaupausen-Validierung ohne CLI |
| test_templates.py | 1 | mitgelieferte Vorlagen im Python-Paket |
| test_tick.py | 6 | Autostart-Helfer in-process; `tick`-CLI bleibt |
| test_verify_queue.py | 9 | `fablib.pipeline` im Hilfsprozess; `runs`-CLI bleibt |

