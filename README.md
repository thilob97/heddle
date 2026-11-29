# Heddle

Heddle ist ein Ticket-System für agentische Arbeit: Ein Mensch schreibt ein
Ticket in einem Satz, ein Orchestrator formuliert es aus und verteilt es,
Agenten setzen um und prüfen, der Mensch nimmt ab. Alle Daten liegen in einer
SQLite-Datenbank; die Oberfläche sind Herdr-Mods.

Der Name kommt vom Webstuhl: Die Litze (*heddle*) hebt gezielt einzelne Fäden
an, damit der Schuss hindurchgeht – so wie der Orchestrator Arbeit an Agenten
verteilt.

## Stand

heddle ist eigenständig: Die frühere Python-CLI `fab` ist abgelöst, es gibt
keine Weitergabe mehr. Alle Befehle des Vertrags laufen nativ; `version` meldet
Version, Build-Datum und Commit aus den Build-Angaben.

- Datenbank: `$HEDDLE_HOME/heddle.db` (SQLite, Schema 5), Standard
  `~/.local/share/heddle`.
- Alte Ablagen werden beim Öffnen migriert: Akteur `fab` → `heddle`,
  Workflow-Aktion `fab` → `heddle`, Anhangspfade absolut, Lesemodelle neu.
  Eine alte `fabric.db` im Datenordner wird zu `heddle.db` umbenannt.
- Der Vertrag unter `docs/contract/` wird von heddle selbst erzeugt:
  `make contract` schreibt den Befehlskatalog (`heddle commands --json`), den
  argparse-Baum und das Schema einer frischen Ablage.

## Betrieb

**Installation**

```sh
make build          # bin/heddle
make install        # sauberen, getaggten Stand nach ~/.local/bin/heddle
```

**Datenordner**

Standard ist `~/.local/share/heddle`; `HEDDLE_HOME` lenkt ihn um. Dort liegen
`heddle.db`, `lock`, `backups/`, `cache/attachments/` und `legacy/`. Der
Anhang-Cache ist über die Einstellung `attachment_cache` umstellbar (absoluter
Pfad, `~` erlaubt), z. B. für Herdrs `image()` innerhalb des App-Verzeichnisses:

```sh
heddle settings set attachment_cache ~/.config/herdr-app/data/heddle-cache
```

**Wächter (launchd, macOS)**

`heddle tick --install` legt `dev.heddle.tick` unter
`~/Library/LaunchAgents` an; `heddle tick --uninstall` entfernt ihn. Fehlt der
Auftrag, legt ihn jeder Aufruf des installierten heddle
(`~/.local/bin/heddle`) selbst an; Entwicklungs-Builds tun das nicht.
`HEDDLE_TICK_AUTOSTART=0|1` erzwingt aus bzw. an,
`HEDDLE_TICK_NO_LAUNCHCTL=1` verhindert `launchctl`-Aufrufe (Tests).

**Umgebungsvariablen**

Alle Variablen heißen `HEDDLE_*`; alte `FAB_*` werden nicht mehr gelesen.
Wichtig: `HEDDLE_HOME`, `HEDDLE_LOCK_TIMEOUT`, `HEDDLE_NOW`,
`HEDDLE_TICK_AUTOSTART`, `HEDDLE_TICK_NO_LAUNCHCTL`,
`HEDDLE_LAUNCH_AGENTS_DIR`, `HEDDLE_ROSTER`, `HEDDLE_PREVIEW_ROOT`,
`HEDDLE_PREVIEW_ID`, `HEDDLE_VERIFY_STALL`, `HEDDLE_VERIFY_WAIT`,
`HEDDLE_WAKE_RETRY_DELAY`, `HEDDLE_CLAUDE_JSON`, `HEDDLE_CLAUDE_PROJECTS`,
`HEDDLE_OMP_SESSIONS`; für Tests zusätzlich `HEDDLE_TEST_GUARD`,
`HEDDLE_TEST_ROOT`, `HEDDLE_TEST_JOBS`, `HEDDLE_TEST_STARTED`,
`HEDDLE_TEST_RELEASE`.

## Entwickeln

```sh
make build          # bin/heddle
make test           # go vet + go test
make acceptance     # Abnahmesuite tests/acceptance gegen bin/heddle
make install        # sauberen, getaggten Stand nach ~/.local/bin/heddle
make contract       # docs/contract/ aus heddle selbst erzeugen
```

**Echte Daten:** Ohne `HEDDLE_HOME` liest heddle die echte Ablage unter
`~/.local/share/heddle`. Tests setzen `HEDDLE_TEST_GUARD=1`; dann verweigert
heddle jedes `HEDDLE_HOME` außerhalb eines Temp-Ordners.
