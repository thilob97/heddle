# Heddle

Heddle ist ein Ticket-System für agentische Arbeit: Ein Mensch schreibt ein
Ticket in einem Satz, ein Orchestrator formuliert es aus und verteilt es,
Agenten setzen um und prüfen, der Mensch nimmt ab. Alle Daten liegen in einer
SQLite-Datenbank; die Oberfläche sind Herdr-Mods.

Der Name kommt vom Webstuhl: Die Litze (*heddle*) hebt gezielt einzelne Fäden
an, damit der Schuss hindurchgeht – so wie der Orchestrator Arbeit an Agenten
verteilt.

## Stand: Umzug von Python nach Go

Heddle ist die Go-Fassung der bisherigen Python-CLI `fab`
(`~/.config/herdr-app/fabric/fab`). Der Umzug läuft Befehl für Befehl:

- `heddle` setzt jeden Befehl des Vertrags selbst um. An die Python-CLI
  (`HEDDLE_FALLBACK`, Standard `~/.config/herdr-app/fabric/fab`) gehen nur noch
  argparse-Formen (`-h`, Abkürzungen, fehlende Optionen) und einzelne
  Fehlertexte aus Python-Bibliotheken.
- Beide arbeiten auf derselben Datenbank (`$FAB_HOME/fabric.db`, Schema 4)
  und schließen sich über dieselbe Sperre (`flock` auf `$FAB_HOME/lock`) aus.
  heddle legt eine fehlende oder alte Ablage selbst an (`migrate`).
- Ziel ist gleiches Verhalten: dieselben Argumente, Ausgaben, JSON-Formate und
  Exit-Codes. Den Vertrag hält `docs/contract/` fest (aus der Python-CLI
  erzeugt mit `scripts/sync-contract.sh`).

Welche Befehle schon nativ laufen, steht in `docs/ROADMAP.md`.

## Entwickeln

```sh
make build          # bin/heddle
make test           # go vet + go test
make acceptance     # Abnahmesuite tests/acceptance gegen bin/heddle
make conformance    # Python-Suite aus herdr-config gegen bin/heddle (bis zur Umbenennung)
make install        # sauberen, getaggten Stand nach ~/.local/bin/heddle
make contract       # docs/contract/ aus der Python-CLI neu erzeugen
```

**Echte Daten:** Ohne `FAB_HOME` liest heddle die echte Ablage unter
`~/.config/herdr-app/data/fabric`. Tests setzen `FAB_TEST_GUARD=1`; dann
verweigert heddle jedes `FAB_HOME` außerhalb eines Temp-Ordners.
