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

Es gibt drei Wege: Installer, Homebrew und deb/rpm-Pakete. Betreibe immer nur
einen davon – sonst greifen PATH und Wächter auf verschiedene Stände zu.

#### Installer (macOS und Linux)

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

#### Homebrew (macOS und Linux)

Der Tap und die Release-Assets sind privat; Homebrew braucht ein Token mit
Lesezugriff. Einmalig:

```sh
gh auth login                      # falls noch nicht geschehen
gh auth setup-git                  # git-Zugang für den Tap-Klon
export HOMEBREW_GITHUB_API_TOKEN=$(gh auth token)
brew tap thilob97/heddle
brew trust thilob97/heddle         # Homebrew 7: fremden Tap einmal freigeben
brew install heddle
```

Das Token muss in jeder Shell gesetzt sein, in der `brew install`,
`brew upgrade` oder `brew fetch` läuft: die Formel lädt die Assets über die
GitHub-API. Sie installiert nach `<prefix>/bin/heddle` (arm64 und intel) und
zeigt im Wächter auf `<prefix>/opt/heddle/bin/heddle`, damit ein Upgrade nicht
ins Leere läuft.

#### deb und rpm (Linux)

Die Pakete für amd64 und arm64 liegen am Release; der Tag bestimmt den
Dateinamen (ohne führendes `v`):

```sh
tag=v0.4.0                                  # Tag des Releases
gh release download "$tag" --repo thilob97/heddle \
  --pattern "heddle_${tag#v}_amd64.deb" --dir /tmp
sudo dpkg -i "/tmp/heddle_${tag#v}_amd64.deb"          # Debian/Ubuntu
# oder: sudo rpm -i --nosignature "/tmp/heddle_${tag#v}_amd64.rpm"

heddle tick --install                      # Wächter als Benutzerin einrichten
```

Die Pakete installieren nur `/usr/bin/heddle`; den Wächter richtet jede
Benutzerin selbst ein (der Hinweis erscheint bei der Installation). Sie sind
nicht GPG-signiert: Fedoras rpm verlangt deshalb `--nosignature` (dnf:
`--nogpgcheck`), Debian/Ubuntu installieren ohne Signaturprüfung des Pakets.

### Update

- Installer: derselbe Befehl. Er ersetzt die Datei atomar und richtet den
  Wächter neu ein.
- Homebrew: `brew upgrade heddle`. Der Wächter zeigt auf
  `<prefix>/opt/heddle/bin/heddle` und läuft nach dem Upgrade weiter.
- deb/rpm: das neue Paket mit `sudo dpkg -i …` bzw.
  `sudo rpm -U --nosignature …` einspielen; der Wächter bleibt eingerichtet.

### Deinstallation

Zuerst den Wächter entfernen (der Installer erledigt das selbst):

```sh
heddle tick --uninstall
```

Danach je nach Weg:

```sh
sh install.sh --uninstall      # Installer: entfernt ~/.local/bin/heddle
brew uninstall heddle          # Homebrew
sudo dpkg -r heddle            # deb; rpm: sudo rpm -e heddle
```

Die Daten bleiben in allen Fällen erhalten unter `~/.local/share/heddle`
(bzw. `$HEDDLE_HOME`).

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

Fehlt der Auftrag, legt ihn jeder Aufruf eines installierten heddle selbst an
(`~/.local/bin/heddle`, Homebrew `<prefix>/opt/heddle/bin/heddle` oder
`/usr/bin/heddle` aus deb/rpm); Entwicklungs-Builds tun das nicht. Der Auftrag
zeigt auf den dauerhaften Programmpfad: bei Homebrew auf
`<prefix>/opt/heddle/bin/heddle`, nicht auf die Version unter `Cellar`, damit
ein `brew upgrade` ihn nicht ins Leere laufen lässt.
`HEDDLE_TICK_AUTOSTART=0|1` erzwingt aus bzw. an,
`HEDDLE_TICK_NO_LAUNCHCTL=1` bzw. `HEDDLE_TICK_NO_SYSTEMCTL=1` verhindert die
jeweiligen Aufrufe (Tests).

### Konfiguration

Alles, was früher nur über Umgebungsvariablen ging, steht in
`~/.config/heddle/config.toml` (bzw. `$XDG_CONFIG_HOME/heddle/config.toml`;
`$HEDDLE_CONFIG` nennt die Datei direkt). Jeder Schlüssel ist der
kleingeschriebene Variablenname ohne `HEDDLE_`. Eine gesetzte, nichtleere
Umgebungsvariable schlägt die Datei, die Datei schlägt den eingebauten
Standard. Pfade dürfen mit `~` beginnen. Unbekannte Schlüssel, falsche Typen
und kaputtes TOML brechen jeden Befehl mit `Fehler: <pfad>: <grund>` ab;
`heddle config path`, `--help` und `--version` funktionieren weiterhin.

| Schlüssel | Umgebungsvariable | Standard |
|---|---|---|
| `home` | `HEDDLE_HOME` | `~/.local/share/heddle` |
| `lock_timeout` | `HEDDLE_LOCK_TIMEOUT` | `30` (Sekunden) |
| `tick_autostart` | `HEDDLE_TICK_AUTOSTART` | `auto` (`on`/`off` oder `true`/`false`) |
| `launch_agents_dir` | `HEDDLE_LAUNCH_AGENTS_DIR` | `~/Library/LaunchAgents` |
| `systemd_user_dir` | `HEDDLE_SYSTEMD_USER_DIR` | `${XDG_CONFIG_HOME:-~/.config}/systemd/user` |
| `claude_json` | `HEDDLE_CLAUDE_JSON` | `~/.claude.json` |
| `claude_projects` | `HEDDLE_CLAUDE_PROJECTS` | `~/.claude/projects` |
| `omp_sessions` | `HEDDLE_OMP_SESSIONS` | `~/.omp/agent/sessions` |
| `preview_root` | `HEDDLE_PREVIEW_ROOT` | `/tmp/heddle-preview` |
| `verify_wait` | `HEDDLE_VERIFY_WAIT` | `1800` (Sekunden) |
| `verify_stall` | `HEDDLE_VERIFY_STALL` | `600` (Sekunden) |
| `wake_retry_delay` | `HEDDLE_WAKE_RETRY_DELAY` | `5` (Sekunden) |

`heddle config path` nennt die Datei, `heddle config show` zeigt jeden
wirksamen Wert mit Quelle (`env`, `datei`, `standard`; `--json` für die
Fenster), `heddle config init` legt eine kommentierte Vorlage an (vorhandene
Datei nur mit `--force` überschreiben). Der Standard-Home aus der Datei gilt
auch für den Wächter: launchd-Plist und systemd-Unit backen ihn als
`HEDDLE_HOME` ein.

Reine Testschalter bleiben Umgebungsvariablen und stehen nicht in der Datei:
`HEDDLE_TEST_GUARD`, `HEDDLE_TEST_ROOT`, `HEDDLE_TEST_JOBS`,
`HEDDLE_TEST_STARTED`, `HEDDLE_TEST_RELEASE`, `HEDDLE_NOW`,
`HEDDLE_TICK_NO_LAUNCHCTL`, `HEDDLE_TICK_NO_SYSTEMCTL` und
`HEDDLE_PREVIEW_ID`. Auch `HEDDLE_ROSTER` (Pfad der Altdatei für die einmalige
Übernahme) bleibt eine reine Umgebungsvariable. Alte `FAB_*`-Variablen werden
nicht mehr gelesen. Roster, Prompts, Vorlagen und Einstellungen bleiben in der
Datenbank.

## Entwickeln

```sh
make build          # bin/heddle
make test           # go vet + go test
make acceptance     # Abnahmesuite tests/acceptance gegen bin/heddle
make install        # sauberen, getaggten Stand nach ~/.local/bin/heddle
make dist           # tar.gz, deb, rpm und checksums.txt nach dist/
make contract       # docs/contract/ aus heddle selbst erzeugen
```

**Echte Daten:** Ohne `HEDDLE_HOME` liest heddle die echte Ablage unter
`~/.local/share/heddle`. Tests setzen `HEDDLE_TEST_GUARD=1`; dann verweigert
heddle jedes `HEDDLE_HOME` außerhalb eines Temp-Ordners.
