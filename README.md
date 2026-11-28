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

- `heddle` kennt einen Teil der Befehle selbst. Alles andere – fehlende
  Befehle, noch nicht übernommene Optionen, eine Ablage, die erst migriert
  werden muss – gibt es unverändert an die Python-CLI weiter
  (`HEDDLE_FALLBACK`, Standard `~/.config/herdr-app/fabric/fab`).
- Beide arbeiten auf derselben Datenbank (`$FAB_HOME/fabric.db`, Schema 4).
  Schema und Migration gehören bis zum Ende des Umzugs der Python-CLI.
- Ziel ist gleiches Verhalten: dieselben Argumente, Ausgaben, JSON-Formate und
  Exit-Codes. Den Vertrag hält `docs/contract/` fest (aus der Python-CLI
  erzeugt mit `scripts/sync-contract.sh`).

Welche Befehle schon nativ laufen, steht in `docs/ROADMAP.md`.

## Entwickeln

```sh
make build          # bin/heddle
make test           # go vet + go test
make conformance    # Python-Testsuite gegen bin/heddle (FAB_REPO=…)
make contract       # docs/contract/ aus der Python-CLI neu erzeugen
```

**Echte Daten:** Ohne `FAB_HOME` liest heddle die echte Ablage unter
`~/.config/herdr-app/data/fabric`. Tests setzen `FAB_TEST_GUARD=1`; dann
verweigert heddle jedes `FAB_HOME` außerhalb eines Temp-Ordners.
