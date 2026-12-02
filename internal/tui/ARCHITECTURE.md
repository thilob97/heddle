# TUI-Architektur

Die Terminal-Oberfläche ist eine dritte Oberfläche neben den Herdr-Mods und
der VS-Code-Erweiterung. Sie liest dieselben Lesemodelle, die auch die Mods
lesen, und schreibt nie selbst: Jede Aktion startet das laufende
`heddle`-Programm mit denselben Argumenten wie die Kommandozeile.

## Schichten

| Datei | Aufgabe |
| --- | --- |
| `model.go` | Wurzelmodell, Ansichtsrouter, Tasten, Laden, Statuszeile, Toasts |
| `data.go` | `Source`-Schnittstelle und `StoreSource` für `read_models` und `meta.rev` |
| `models.go` | typisierte Lesemodelle, Status- und Inbox-Gruppen, Sortierung |
| `filters.go` | Filter (Fabric, Team, Repo, Zuständige, Suche) |
| `action.go` | `Action`, `Runner` (self-exec mit Zeitlimit), Argumentbauer |
| `keys.go` | `KeyMap` und Hilfeabschnitte |
| `theme.go` | Farben, Agentenfarben c1…c6, Statusfarben |
| `views.go` | Kopf-, Filter- und Statuszeile, Posteingang, Hilfe, Filter- und Eingabefelder |
| `tickets.go` | Ticketliste |
| `board.go` | Statusspalten, Karten mit Prüf-/Urteilspunkten, Wartemarke und Alter |
| `detail.go` | Ticketdetail: Ansicht, Zeilenpuffer und Ladezustand |
| `detail_sections.go` | Detailabschnitte: Kopf, Liegezeiten, Blocker, Prüflauf, Vorschläge, Text, Verlauf, Sitzungen, Anhänge, Änderungen |
| `detail_extras.go` | Zusatzdaten in-process: `events`, Diff-Logik, `subagents`, Anhänge; Öffnen mit dem Systemöffner |
| `detail_actions.go` | Detailtasten und modale Flächen: Status, Zuweisen, Prüfen, Beauftragen, Wecken, Abnahme, Zurückweisen, Verwerfen, Vorschläge, Anhänge, Prüflauf, Diff-Betrachter |
| `markdown.go` | Markdown über goldmark-AST und Lip Gloss, ohne Syntaxhervorhebung |
| `newticket.go` | Formular für Satz, Vorlage oder Issue samt Repo- und Weckwahl |
| `autopilot.go` | Autopilot-Panel: Status, Log, Start/Ziel, Stopp, Fortsetzen |
| `palette.go` | Kommandopalette (`:`) und Pager für Befehlsausgaben |
| `flowmsg.go` | Nachrichten der Flüsse vor dem allgemeinen Update |
| `util.go` | Breite, Kürzen, Auffüllen, Zeitangaben |

Der Posteingang liegt in `views.go` (`inboxView`), weil er denselben
Zeilenrahmen wie die übrigen Ansichten nutzt.

## Datenfluss

```
read_models.index ──┐
read_models.ticket  ├── StoreSource.Load/LoadTicket ── indexLoadedMsg / ticketLoadedMsg
meta.rev ───────────┘                                      │
                                                           ▼
                                       Update ──► Model.snapshot / Model.detail
                                                           │
                                                           ▼
                                                         View
```

- Gelesen wird ohne `flock`; `StoreSource` nutzt eine bereits geöffnete
  `store.DB`. `bootstrap.Ensure` und `store.Open` erledigt der Befehl
  `internal/cli/tui.go`.
- Ein Poll-Tick fragt jede Sekunde `meta.rev` ab (`pollTickMsg` → `revMsg`).
  Ändert sich die Revision, wird der Index neu geladen; bei offenem Detail
  zusätzlich `ticket:<id>`. Schreibende Aktionen erhöhen die Revision, die
  Ansicht folgt also von selbst.
- Eine frische Ablage ohne `read_models.index` ergibt einen leeren Stand,
  keinen Fehler.
- Filter und Suche wirken nur auf die Anzeige, nie auf die Ablage.

## Nachrichten

| Typ | Bedeutung |
| --- | --- |
| `pollTickMsg` | eine Sekunde vergangen; Revision abfragen |
| `revMsg` | Revision gelesen (oder Fehler) |
| `indexLoadedMsg` | `Snapshot` geladen |
| `ticketLoadedMsg` | `ticket:<id>` geladen |
| `actionDoneMsg` | self-exec beendet; `Result` mit Ausgabe, Exit-Code, Dauer |
| `tea.WindowSizeMsg` | Größe geändert; Ansichten rechnen neu |
| `tea.KeyMsg` | Taste; zuerst Overlays, dann Seite |

Alle Zustandsübergänge laufen durch `Update`. Ein Test kann deshalb ohne
Terminal Tasten senden und `View()` prüfen (`update_test.go`).

## Eine Ansicht hinzufügen

1. Neuen `page`-Wert in `model.go` anlegen und in `setTab`/`switchTab`
   aufnehmen, falls es eine Registerkarte wird.
2. `func (m *Model) xView(height int) string` schreiben; die Funktion muss
   genau `height` Zeilen liefern (`frame` hilft) und `m.width` beachten.
3. In `pageView` und `handleKey` einen Zweig ergänzen.
4. Tasten in `keys.go` als Binding aufnehmen und in `HelpSections` nennen.
5. Test: Fixture in `Snapshot` legen, `newTestModel`, Tasten senden und
   Cursor-/Seitenzustand prüfen.

Längere Inhalte bekommen eine eigene Zeilenliste mit `Scroll` im Zustand
(siehe `detailState`); die Ansicht schneidet daraus ein Fenster.

## Eine Aktion hinzufügen

1. In `action.go` einen Konstruktor bauen, der exakt die CLI-Argumente
   liefert. `UseActor` nur setzen, wenn der Befehl `--from` kennt; lange
   Läufe (`verify`, `accept`) setzen `Timeout: DefaultLongTimeout`.
2. Im Modell `m.startAction(action)` aufrufen. Während der Laufzeit zeigt die
   Statuszeile den Spinner, danach `actionDoneMsg` die erste Ausgabezeile
   (Fehler in Rot). Bei Erfolg wird der Index neu geladen.
3. Destruktive oder mehrstufige Aktionen nie im TUI nachbauen. Neue
   Schreibwege gehören zuerst in die CLI und den Vertrag.
4. Test in `action_test.go` für die Argumente; der `Runner` wird über den
   Testbinary-Helfer ohne echtes heddle geprüft.

Der Akteur kommt aus `heddle tui --from NAME` (Standard `mensch`) und wird
vom `Runner` an Befehle mit `--from` gehängt.

## Gestaltung und Grenzen

- Deutsch, ruhig, dicht; Statusfarben und Agentenfarben c1…c6 wie im Board.
- `NO_COLOR` und `TERM=dumb` schalten Farben ab; die Markdown-Ausgabe wird
  dann von Steuerzeichen befreit.
- Mindestens 80×24. Das Board zeigt alle sechs Statusspalten; unter 72
  Spalten schiebt `h`/`l` ein Fenster aus kompakten Spalten.
- Maus ist nicht belegt; die Tastatur deckt alle Funktionen ab.
- Palette, neues Ticket, Autopilot und Pager sind modale Flächen über
  `pageView` (`handleOverlayKeys`); sie ändern die Datenschicht nicht.
- Der Befehlskatalog der Palette kommt aus `internal/contract` – dieselben
  Bytes wie `heddle commands --json`.
- Das Detail liest Zusatzdaten über `StoreSource.LoadDetailExtras` (Ereignisse,
  Diff-Zusammenfassung, Subagenten, Anhänge) und `LoadDiffFile`; beides läuft
  in-process neben dem Lesemodell. Die Abnahme ist erst möglich, wenn jede
  Diff-Datei im Betrachter geöffnet wurde (`changeGate`), und fragt vorher
  nach (`A`, `p` wechselt `--pr-only`).
