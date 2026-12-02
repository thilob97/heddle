# Heddle

Heddle ist ein Ticket-System für agentische Arbeit: Ein Mensch schreibt ein
Ticket in einem Satz, ein Orchestrator formuliert es aus und verteilt es,
Agenten setzen um und prüfen, der Mensch nimmt ab. Alle Daten liegen in einer
SQLite-Datenbank; die Oberfläche sind Herdr-Mods.

Der Name kommt vom Webstuhl: Die Litze (*heddle*) hebt gezielt einzelne Fäden
an, damit der Schuss hindurchgeht – so wie der Orchestrator Arbeit an Agenten
verteilt.

## Screenshots

Aufgenommen mit [VHS](https://github.com/charmbracelet/vhs) im Container,
Dracula-Theme, rund 100×30 Zeichen. Die Demo-Ablage entsteht aus
`docs/tapes/*.tape` mit `make demo` in einem eigenen Docker-Volume; die echte
Ablage unter `~/.local/share/heddle` bleibt unberührt.

| Tickets | Ticket mit Prüflauf |
| --- | --- |
| <img src="docs/screenshots/list.png" width="540" alt="heddle list: Tickets nach Status"> | <img src="docs/screenshots/show.png" width="540" alt="heddle show T-3: Prüflauf und Abnahmekriterien"> |
| `heddle list` | `heddle show T-3` |
| **Inbox** | **Report** |
| <img src="docs/screenshots/inbox.png" width="540" alt="heddle inbox: Prüfung und offene Frage"> | <img src="docs/screenshots/report.png" width="540" alt="heddle report: Durchsatz, Prüfungen, Läufe"> |
| `heddle inbox` | `heddle report` |

<img src="docs/screenshots/help.png" width="720" alt="heddle --help: der Befehlskatalog">

## Videos

Drei Abläufe aus derselben Demo, je 10–30 Sekunden. Das GIF läuft direkt in
der README; der Link daneben öffnet das MP4.

**Neues Ticket → Liste → Ticket** (11 s):
[<img src="docs/videos/new-ticket.gif" width="640" alt="heddle new, list und show">](docs/videos/new-ticket.mp4)
– [MP4](docs/videos/new-ticket.mp4)

**Kommentar mit @mensch → Ereignisse → Verlauf** (12 s):
[<img src="docs/videos/comment.gif" width="640" alt="heddle comment mit @mensch und events">](docs/videos/comment.mp4)
– [MP4](docs/videos/comment.mp4)

**Prüffall: Diff → verify → accept** (12 s):
[<img src="docs/videos/review.gif" width="640" alt="heddle diff, verify und accept">](docs/videos/review.mp4)
– [MP4](docs/videos/review.mp4)

Neu aufnehmen: `make demo` (alles), `./scripts/demo.sh screenshots` oder
`./scripts/demo.sh videos`.

## Oberfläche in Herdr

Die Herdr-Mods für heddle – Fabric-Fenster, Seitenleiste, Toast und die
gefilterte Agentenliste – liegen in
[thilob97/heddle-herdr](https://github.com/thilob97/heddle-herdr). Sie finden
CLI und Datenordner selbst (`HEDDLE_BIN`, `~/.local/bin`, Homebrew,
`/usr/local/bin`, `/usr/bin`, `PATH`; Datenordner über
`heddle config show --json`).

```sh
curl -fsSL https://raw.githubusercontent.com/thilob97/heddle-herdr/main/install.sh | sh
```

## Terminal-Oberfläche (TUI)

`heddle tui` öffnet die Ablage im LazyGit-Stil: links ein Stapel aus
Status, Posteingang, Tickets, Agenten und Autopilot, rechts das Hauptfenster
mit den Reitern Ticket, Verlauf, Änderungen und Diff. Dieselbe Ablage,
dieselben Lesemodelle, dieselben Schreibbefehle. Die Oberfläche liest ohne
Sperre und ruft für Aktionen `heddle` selbst auf.

```sh
heddle tui            # Akteur für Kommentare: mensch
heddle tui --from ich # eigener Akteur
```

<img src="docs/screenshots/tui-detail.png" width="900" alt="heddle tui: Ticket T-3 im Hauptfenster mit Reitern Ticket, Verlauf, Änderungen und Diff">

| Übersicht mit Seitenleisten | Board im Vollbild |
| --- | --- |
| <img src="docs/screenshots/tui-inbox.png" width="450" alt="heddle tui: Status, Posteingang, Tickets, Agenten und Autopilot links, Ticketdetail rechts"> | <img src="docs/screenshots/tui-board.png" width="450" alt="heddle tui: Board mit allen Statusspalten im Vollbild"> |
| **Diff-Reiter** | **Verlauf** |
| <img src="docs/screenshots/tui-diff.png" width="450" alt="heddle tui: Diff-Reiter mit Dateiliste und farbigen Diff-Zeilen"> | <img src="docs/screenshots/tui-history.png" width="450" alt="heddle tui: Verlauf mit Kommentaren und Ereignissen von T-3"> |
| **Befehlsprotokoll** | **Hilfe-Popup** |
| <img src="docs/screenshots/tui-command-log.png" width="450" alt="heddle tui: Befehlsprotokoll mit ausgeführten heddle-Befehlen und Ergebnissen"> | <img src="docs/screenshots/tui-help.png" width="450" alt="heddle tui: mittiges Hilfe-Popup mit Tasten für die gewählte Leiste"> |
| **Neues Ticket** | **Kommandopalette** |
| <img src="docs/screenshots/tui-new-ticket.png" width="450" alt="heddle tui: Formular für ein neues Ticket"> | <img src="docs/screenshots/tui-palette.png" width="450" alt="heddle tui: Kommandopalette mit allen Befehlen"> |
| **Autopilot** | **Schmal: 80×24** |
| <img src="docs/screenshots/tui-autopilot.png" width="450" alt="heddle tui: Autopilot-Panel mit Startformular"> | <img src="docs/screenshots/tui-narrow.png" width="450" alt="heddle tui: kompakte Ansicht bei 80 Spalten und 24 Zeilen"> |

[<img src="docs/videos/tui.gif" width="900" alt="heddle tui: Posteingang, Ticket, Diff-Reiter, Kommentar und Befehlsprotokoll">](docs/videos/tui.mp4)
– [MP4](docs/videos/tui.mp4)

Im Rundgang: Posteingang ansehen, das Ticket im Hauptfenster öffnen, mit
`[`/`]` zum Diff-Reiter wechseln, einen Kommentar senden und den Lauf im
Befehlsprotokoll (`@`) sehen.

| Tasten | Wirkung |
| --- | --- |
| `1`–`5` | Status, Posteingang, Tickets, Agenten, Autopilot |
| `tab` / `shift+tab`, `h` / `l` | nächste / vorige Leiste |
| `j` `k` | Eintrag bewegen, im Hauptfenster blättern |
| `g` `G` | Anfang / Ende |
| `enter` | Hauptfenster fokussieren |
| `esc` | zurück zur Seitenleiste, Filter löschen, Board schließen |
| `[` `]` | Reiter Ticket · Verlauf · Änderungen · Diff |
| `f` `/` | Filter / Suche in der aktuellen Leiste |
| `r` | neu laden |
| `b` `@` | Board im Vollbild / Befehlsprotokoll |
| `c` | kommentieren |
| `PgUp` `PgDn` | seitenweise hoch / runter |
| `s` `a` | Status setzen / zuweisen |
| `v` `d` `w` | prüfen / beauftragen / wecken |
| `A` `R` `D` | abnehmen / zurückweisen / verwerfen |
| `x` `o` `V` `C` | Diff / Anhänge / Vorschläge / Prüflauf |
| `n` `:` `ctrl+a` | neues Ticket / Kommandopalette / Autopilot |
| `S` `E` `u` | Autopilot starten / stoppen / fortsetzen |
| `?` `q` | Hilfe / beenden |

Farben folgen `NO_COLOR`; ab 80×24 ist die Oberfläche vollständig, unter 72
Spalten stehen Leiste und Hauptfenster untereinander. Der Aufbau für weitere
Ansichten steht in
[`internal/tui/ARCHITECTURE.md`](internal/tui/ARCHITECTURE.md).

## Stand

heddle ist eigenständig: Alle Befehle des Vertrags laufen nativ; `version`
meldet Version, Build-Datum und Commit aus den Build-Angaben.

- Datenbank: `$HEDDLE_HOME/heddle.db` (SQLite, Schema 5), Standard
  `~/.local/share/heddle` (Windows: `%LOCALAPPDATA%\heddle`). Eine Datenbank
  mit anderem Schema wird nicht geöffnet; `heddle migrate` legt eine frische
  Datenbank an oder meldet den Stand der bestehenden.
- Der Vertrag unter `docs/contract/` wird von heddle selbst erzeugt:
  `make contract` schreibt den Befehlskatalog (`heddle commands --json`), den
  Kommandobaum und das Schema einer frischen Ablage.

## Architektur

Die CLI ist eine dünne Schicht über Pakete mit je einer Aufgabe:

- `internal/cli` und `internal/cliparse` verteilen Aufrufe und prüfen die
  Kommandozeile; `internal/contract` hält den Befehlskatalog.
- `internal/store` öffnet die SQLite-Datenbank und schreibt Transaktionen;
  `internal/lifecycle` schreibt Tickets, `internal/index` baut daraus die
  Lesemodelle und Textausgaben, `internal/reports` wertet sie aus.
- `internal/config` und `internal/roster` pflegen den Roster,
  `internal/repowrite` die Dateien im Repo, `internal/gitflow` die
  Git-Abläufe.
- `internal/wake`, `internal/tick`, `internal/autopilot` und `internal/flows`
  wecken Agenten, erkennen Stillstand und führen Workflows aus.
- `internal/pipeline` startet Prüfläufe, `internal/preview` die
  Herdr-Vorschau; `internal/hc` und `internal/proc` sprechen die
  Hilfsprogramme und Prozesse an.
- `internal/tui` ist die Terminal-Oberfläche: Lesemodelle, Aktionen über das
  eigene Programm, Ansichten mit Bubble Tea.
- `internal/jsonv` ist der geordnete JSON-Wert mit Go-Formatierung.

## Betrieb

### Installation

Es gibt vier Wege: Installer (macOS/Linux), PowerShell-Installer (Windows),
Homebrew und deb/rpm-Pakete. Betreibe immer nur einen davon – sonst greifen
PATH und Wächter auf verschiedene Stände zu.

#### Installer (macOS und Linux)

Der Installer richtet heddle unter macOS und Linux (amd64 und arm64) ohne Go
ein: er lädt das passende Release-Archiv von GitHub, prüft die SHA-256-Summe
und legt die Datei atomar nach `~/.local/bin/heddle`. Danach richtet er den
Wächter ein (macOS: launchd, Linux: systemd-User-Timer). Ohne `--version`
nimmt er das neueste Release.

```sh
curl -fsSL https://raw.githubusercontent.com/thilob97/heddle/main/install.sh | sh
```

Eine bestimmte Version oder weitere Optionen:

```sh
curl -fsSL https://raw.githubusercontent.com/thilob97/heddle/main/install.sh |
  sh -s -- --version v0.4.0
```

Einmal heruntergeladen, lassen sich alle Optionen direkt nutzen:

```sh
sh install.sh --dir ~/bin --no-watcher
sh install.sh --from-dir dist # offline aus einem gebauten make dist
```

#### Windows (PowerShell)

Der PowerShell-Installer richtet heddle unter Windows (amd64 und arm64) ohne
Go ein und läuft mit PowerShell 5.1 und 7: er lädt das passende Release-Zip
von GitHub, prüft die SHA-256-Summe und legt `heddle.exe` samt `heddlew.exe`
atomar nach `%LOCALAPPDATA%\Programs\heddle`. Danach trägt er den Ordner in den
PATH des Benutzers ein (ein neues Terminal ist nötig) und richtet den Wächter
über die Aufgabenplanung ein. Ohne `-Version` nimmt er das neueste Release.

```powershell
irm https://raw.githubusercontent.com/thilob97/heddle/main/install.ps1 | iex
```

Eine bestimmte Version oder weitere Optionen – die Parameter gehen an das
Skript aus dem Netz:

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/thilob97/heddle/main/install.ps1))) `
  -Version v0.4.0 -NoWatcher
```

Beim reinen Einzeiler setzt man die Optionen über Umgebungsvariablen; ein
Parameter hat Vorrang, die Variablen gelten nur, solange er fehlt:

```powershell
$env:HEDDLE_INSTALL_VERSION = 'v0.4.0'
$env:HEDDLE_INSTALL_NO_WATCHER = '1'
irm https://raw.githubusercontent.com/thilob97/heddle/main/install.ps1 | iex
Remove-Item Env:HEDDLE_INSTALL_VERSION, Env:HEDDLE_INSTALL_NO_WATCHER
```

Einmal heruntergeladen, lassen sich alle Optionen direkt nutzen:

```powershell
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Dir D:\bin\heddle -NoWatcher
powershell -ExecutionPolicy Bypass -File .\install.ps1 -FromDir dist  # offline aus einem gebauten make dist
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Uninstall
```

| Parameter | Umgebungsvariable (Einzeiler) | Bedeutung |
|---|---|---|
| `-Version vX.Y.Z` | `HEDDLE_INSTALL_VERSION` | Release-Tag (Standard: neuestes Release) |
| `-Dir DIR` | `HEDDLE_INSTALL_DIR` | Zielordner (Standard: `%LOCALAPPDATA%\Programs\heddle`) |
| `-FromDir DIR` | `HEDDLE_INSTALL_FROM_DIR` | offline aus einem gebauten `make dist` |
| `-NoWatcher` | `HEDDLE_INSTALL_NO_WATCHER=1` | Wächter nicht einrichten |
| `-Uninstall` | `HEDDLE_INSTALL_UNINSTALL=1` | Wächter, Dateien und PATH-Eintrag entfernen; die Daten bleiben |

#### Homebrew (macOS und Linux)

```sh
brew install thilob97/heddle/heddle
```

Die Formel installiert nach `<prefix>/bin/heddle` (arm64 und intel) und zeigt
im Wächter auf `<prefix>/opt/heddle/bin/heddle`, damit ein Upgrade nicht ins
Leere läuft.

#### deb und rpm (Linux)

Die Pakete für amd64 und arm64 liegen am Release; der Tag bestimmt den
Dateinamen (ohne führendes `v`):

```sh
tag=v0.4.0                                  # Tag des Releases
base=https://github.com/thilob97/heddle/releases/download/$tag
curl -LO "$base/heddle_${tag#v}_amd64.deb"
sudo dpkg -i "heddle_${tag#v}_amd64.deb"          # Debian/Ubuntu
# oder: curl -LO "$base/heddle_${tag#v}_amd64.rpm"
#       sudo rpm -i --nosignature "heddle_${tag#v}_amd64.rpm"

heddle tick --install                      # Wächter als Benutzerin einrichten
```

Die Pakete installieren nur `/usr/bin/heddle`; den Wächter richtet jede
Benutzerin selbst ein (der Hinweis erscheint bei der Installation). Sie sind
nicht GPG-signiert: Fedoras rpm verlangt deshalb `--nosignature` (dnf:
`--nogpgcheck`), Debian/Ubuntu installieren ohne Signaturprüfung des Pakets.

### Update

- Installer: derselbe Befehl. Er ersetzt die Datei atomar und richtet den
  Wächter neu ein. Unter Windows ist das erneut `install.ps1` (bzw.
  `irm … | iex`); er ersetzt beide Dateien atomar.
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
sh install.sh --uninstall      # Installer (macOS/Linux): entfernt ~/.local/bin/heddle
brew uninstall heddle          # Homebrew
sudo dpkg -r heddle            # deb; rpm: sudo rpm -e heddle
```

```powershell
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Uninstall  # Windows
```

Die Daten bleiben in allen Fällen erhalten: `~/.local/share/heddle`
(macOS/Linux) bzw. `%LOCALAPPDATA%\heddle` (Windows), sonst `$HEDDLE_HOME`.

### Datenordner

Standard ist `~/.local/share/heddle` (Windows: `%LOCALAPPDATA%\heddle`);
`HEDDLE_HOME` lenkt ihn um. Dort liegen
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

Unter Windows legt `heddle tick --install` über `schtasks` den Task
`heddle tick` in der Aufgabenplanung an: Auslöser „bei Anmeldung, danach jede
Minute“, Ausführung als angemeldete Benutzerin. Der Task startet
`heddlew.exe tick` – ein fensterloses Hilfsprogramm neben `heddle.exe`, das
`heddle.exe tick` ohne Konsolenfenster ausführt; `heddle tick --uninstall`
löscht den Task mit `schtasks /Delete`. Fehlt `heddlew.exe`, fällt der Wächter
auf `heddle.exe` zurück (funktioniert, blinkt aber jede Minute ein
Konsolenfenster auf). Der Task backt kein `HEDDLE_HOME` ein; er erbt die
Benutzerumgebung und liest sonst die Konfigurationsdatei.

Fehlt der Auftrag, legt ihn jeder Aufruf eines installierten heddle selbst an
(`~/.local/bin/heddle`, Homebrew `<prefix>/opt/heddle/bin/heddle`,
`/usr/bin/heddle` aus deb/rpm oder unter Windows
`%LOCALAPPDATA%\Programs\heddle\heddle.exe`); Entwicklungs-Builds tun das
nicht. Der Auftrag zeigt auf den dauerhaften Programmpfad: bei Homebrew auf
`<prefix>/opt/heddle/bin/heddle`, nicht auf die Version unter `Cellar`, damit
ein `brew upgrade` ihn nicht ins Leere laufen lässt.
`HEDDLE_TICK_AUTOSTART=0|1` erzwingt aus bzw. an,
`HEDDLE_TICK_NO_LAUNCHCTL=1`, `HEDDLE_TICK_NO_SYSTEMCTL=1` bzw.
`HEDDLE_TICK_NO_SCHTASKS=1` verhindert die jeweiligen Aufrufe (Tests).

### Konfiguration

Alles, was früher nur über Umgebungsvariablen ging, steht in
`~/.config/heddle/config.toml` (bzw. `$XDG_CONFIG_HOME/heddle/config.toml`;
unter Windows `%APPDATA%\heddle\config.toml`; `$HEDDLE_CONFIG` nennt die Datei
direkt). Jeder Schlüssel ist der
kleingeschriebene Variablenname ohne `HEDDLE_`. Eine gesetzte, nichtleere
Umgebungsvariable schlägt die Datei, die Datei schlägt den eingebauten
Standard. Pfade dürfen mit `~` beginnen. Unbekannte Schlüssel, falsche Typen
und kaputtes TOML brechen jeden Befehl mit `Fehler: <pfad>: <grund>` ab;
`heddle config path`, `--help` und `--version` funktionieren weiterhin.

| Schlüssel | Umgebungsvariable | Standard |
|---|---|---|
| `home` | `HEDDLE_HOME` | `~/.local/share/heddle` (Windows: `%LOCALAPPDATA%\heddle`) |
| `lock_timeout` | `HEDDLE_LOCK_TIMEOUT` | `30` (Sekunden) |
| `tick_autostart` | `HEDDLE_TICK_AUTOSTART` | `auto` (`on`/`off` oder `true`/`false`) |
| `launch_agents_dir` | `HEDDLE_LAUNCH_AGENTS_DIR` | `~/Library/LaunchAgents` |
| `systemd_user_dir` | `HEDDLE_SYSTEMD_USER_DIR` | `${XDG_CONFIG_HOME:-~/.config}/systemd/user` |
| `claude_json` | `HEDDLE_CLAUDE_JSON` | `~/.claude.json` |
| `claude_projects` | `HEDDLE_CLAUDE_PROJECTS` | `~/.claude/projects` |
| `hc` | `HEDDLE_HC` | – (gesucht: neben heddle, `~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin`, `PATH`) |
| `herdr_app` | `HEDDLE_HERDR_APP` | – (gleiche Suche wie `hc`) |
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
`HEDDLE_HOME` ein; unter Windows backt der Task kein `HEDDLE_HOME` ein und
erbt stattdessen die Benutzerumgebung.

Reine Testschalter bleiben Umgebungsvariablen und stehen nicht in der Datei:
`HEDDLE_TEST_GUARD`, `HEDDLE_TEST_ROOT`, `HEDDLE_TEST_JOBS`,
`HEDDLE_TEST_STARTED`, `HEDDLE_TEST_RELEASE`, `HEDDLE_NOW`,
`HEDDLE_TICK_NO_LAUNCHCTL`, `HEDDLE_TICK_NO_SYSTEMCTL`,
`HEDDLE_TICK_NO_SCHTASKS` und `HEDDLE_PREVIEW_ID`. Roster, Prompts, Vorlagen
und Einstellungen bleiben in der Datenbank.

## Entwickeln

```sh
make build          # bin/heddle
make test           # go vet + go test
make acceptance     # Abnahmesuite tests/acceptance gegen bin/heddle
make install        # sauberen, getaggten Stand nach ~/.local/bin/heddle
make dist           # tar.gz/zip, deb, rpm und checksums.txt nach dist/
make contract       # docs/contract/ aus heddle selbst erzeugen
make demo           # Screenshots und Videos aus docs/tapes neu aufnehmen
```

**Echte Daten:** Ohne `HEDDLE_HOME` liest heddle die echte Ablage unter
`~/.local/share/heddle`. Tests setzen `HEDDLE_TEST_GUARD=1`; dann verweigert
heddle jedes `HEDDLE_HOME` außerhalb eines Temp-Ordners.
