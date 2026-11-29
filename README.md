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

### Installation

Der Installer richtet heddle unter macOS und Linux (amd64 und arm64) ohne Go
ein: er lädt das passende Release-Archiv, prüft die SHA-256-Summe und legt die
Datei atomar nach `~/.local/bin/heddle`. Danach richtet er den Wächter ein
(macOS: launchd, Linux: systemd-User-Timer). Ohne `--version` nimmt er das
neueste Release; eine bestimmte Version: `… | sh -s -- --version v0.3.0`.

Das Repository ist privat; der Installer braucht Zugriff auf die Releases.
Mit angemeldetem `gh` (empfohlen):

```sh
gh api repos/thilob97/heddle/contents/install.sh -H "Accept: application/vnd.github.raw+json" | sh
```

Mit einem Token (`GITHUB_TOKEN` oder `GH_TOKEN`, Lesezugriff auf Releases):

```sh
curl -fsSL -H "Authorization: Bearer $GITHUB_TOKEN" -H "Accept: application/vnd.github.raw+json" https://api.github.com/repos/thilob97/heddle/contents/install.sh | sh
```

Einmal heruntergeladen und geprüft lässt sich `install.sh` auch direkt starten:

```sh
sh install.sh                 # neuestes Release nach ~/.local/bin/heddle
sh install.sh --version v0.3.0
sh install.sh --dir ~/bin --no-watcher
sh install.sh --from-dir dist # offline aus einem gebauten make dist
```

### Update

Derselbe Befehl: der Installer ersetzt die Datei atomar und richtet den
Wächter neu ein.

### Deinstallation

```sh
sh install.sh --uninstall
```

entfernt den Wächter (über `heddle tick --uninstall`) und
`~/.local/bin/heddle`. Die Daten bleiben erhalten unter
`~/.local/share/heddle` (bzw. `$HEDDLE_HOME`).

### Datenordner

Standard ist `~/.local/share/heddle`; `HEDDLE_HOME` lenkt ihn um. Dort liegen
`heddle.db`, `lock`, `backups/`, `cache/attachments/` und `legacy/`. Der
Anhang-Cache ist über die Einstellung `attachment_cache` umstellbar (absoluter
Pfad, `~` erlaubt), z. B. für Herdrs `image()` innerhalb des App-Verzeichnisses:

```sh
heddle settings set attachment_cache ~/.config/herdr-app/data/heddle-cache
```

### Wächter

`heddle tick --install` richtet den Wächter ein, `heddle tick --uninstall`
entfernt ihn. Unter macOS legt er `dev.heddle.tick` unter
`~/Library/LaunchAgents` an. Unter Linux schreibt er die User-Units
`heddle-tick.service` und `heddle-tick.timer` nach
`${XDG_CONFIG_HOME:-~/.config}/systemd/user` (überschreibbar mit
`HEDDLE_SYSTEMD_USER_DIR`), lädt sie mit `systemctl --user daemon-reload` und
startet den Timer mit `systemctl --user enable --now heddle-tick.timer`;
`--uninstall` deaktiviert ihn und entfernt beide Dateien. Der Timer läuft eine
Minute nach dem Anmelden und danach jede Minute. Fehlt `systemctl` oder die
User-Session, bleiben die Unit-Dateien liegen und heddle nennt den Fehler als
Hinweis.

Fehlt der Auftrag, legt ihn jeder Aufruf des installierten heddle
(`~/.local/bin/heddle`) selbst an; Entwicklungs-Builds tun das nicht.
`HEDDLE_TICK_AUTOSTART=0|1` erzwingt aus bzw. an,
`HEDDLE_TICK_NO_LAUNCHCTL=1` bzw. `HEDDLE_TICK_NO_SYSTEMCTL=1` verhindert die
jeweiligen Aufrufe (Tests).

### Umgebungsvariablen

Alle Variablen heißen `HEDDLE_*`; alte `FAB_*` werden nicht mehr gelesen.
Wichtig: `HEDDLE_HOME`, `HEDDLE_LOCK_TIMEOUT`, `HEDDLE_NOW`,
`HEDDLE_TICK_AUTOSTART`, `HEDDLE_TICK_NO_LAUNCHCTL`,
`HEDDLE_TICK_NO_SYSTEMCTL`, `HEDDLE_LAUNCH_AGENTS_DIR`, `HEDDLE_SYSTEMD_USER_DIR`, `HEDDLE_ROSTER`, `HEDDLE_PREVIEW_ROOT`,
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
make dist           # Release-Artefakte für macOS/Linux nach dist/
make contract       # docs/contract/ aus heddle selbst erzeugen
```

**Echte Daten:** Ohne `HEDDLE_HOME` liest heddle die echte Ablage unter
`~/.local/share/heddle`. Tests setzen `HEDDLE_TEST_GUARD=1`; dann verweigert
heddle jedes `HEDDLE_HOME` außerhalb eines Temp-Ordners.
