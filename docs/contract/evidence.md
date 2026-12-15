# Abnahmekriterien und Belege (`heddle.evidence/1`)

Ein Ticket kann maschinell prüfbare Abnahmekriterien tragen. heddle wertet sie
bei jedem Lesen gegen die vorhandenen Prüfläufe und den HEAD des Worktrees
aus; gespeichert wird nur, was der Mensch festgelegt oder bestätigt hat.

**Leitregel:** Orchestrator und Mensch legen fest, *was* geprüft wird;
Umsetzer und Prüfer belegen nur, *dass* es geprüft wurde.

Der Orchestrator **muss** beim Ausformulieren je Punkt unter
„## Abnahmekriterien“ ein Kriterium anlegen: `dispatch` verweigert Tickets
ohne festgelegte Kriterien, der Autostart nennt sie mit „keine festgelegten
Abnahmekriterien“. Die Roster-Einstellung `require_criteria` (Standard an;
`heddle settings set require_criteria aus`) schaltet diese Pflicht ab. Bestehende Ablagen bekommen den Abschnitt „## Abnahmekriterien“ im
Orchestrator-Prompt über die Migration auf Schema 6.

## Ablage

Die Kriterien stehen im Ticket unter `criteria` (kein neues Tabellenschema):

```json
{"id": "AC-1", "text": "Import schreibt nach /movies",
 "step": "unit", "command": "go test ./internal/import/...",
 "manual": false, "rev": 1, "by": "mensch", "at": 1765700000000}
```

- `step` ist der Name eines Schritts aus `.fabric/pipeline.json` (oder
  `verify.sh`) der **Hauptablage** des Repos, nicht des Agenten-Worktrees.
  `command` ist das Kommando dieses Schritts zum Zeitpunkt des Festlegens.
- Manuelle Kriterien haben `manual: true` und nach der Bestätigung
  `confirmed: {by, head, at, note, rev}`.
- Jede Änderung erhöht `rev`, setzt `at` neu und verwirft eine Bestätigung.

Belege sind die bestehenden Pipeline-Läufe (`pipeline_runs`,
`pipeline_steps`) mit Auslöser `verify` im Worktree des Tickets. Die Probe
des Merge-Stands bei `handover` läuft in einem eigenen Ordner und zählt nicht.

## Zustand eines Kriteriums

Maßgeblich ist der jüngste abgeschlossene Lauf, der nach `at` der aktuellen
Fassung begann.

| Zustand  | Bedingung |
|----------|-----------|
| `open`   | kein solcher Lauf, Schritt übersprungen, oder manuell unbestätigt |
| `met`    | Schritt grün, Kommando gleich dem festgelegten, Lauf-HEAD = aktueller HEAD, Worktree sauber; manuell: bestätigt auf aktuellem HEAD und aktueller Fassung |
| `missed` | Schritt rot, fehlt im Lauf, oder Kommando weicht vom festgelegten ab |
| `stale`  | grün bzw. bestätigt, aber auf anderem HEAD oder mit uncommitteten Änderungen |

Ein Kommando-Vergleich schützt die Kommandozeile, nicht den Inhalt eines
Skripts, das sie aufruft (`sh .fabric/verify.sh`).

## Befehle

```
heddle criterion add ID TEXT (--step NAME | --manual) --from NAME [--unlock --reason TEXT]
heddle criterion edit ID AC [--text T] [--step NAME | --manual] --from NAME [--unlock --reason TEXT]
heddle criterion rm ID AC --from NAME [--unlock --reason TEXT]
heddle criterion confirm ID AC --note TEXT --from NAME
heddle criterion list ID [--json]
heddle accept ID [--force --reason TEXT]
```

- Ab Status `doing` sind Kriterien eingefroren; ändern nur mit
  `--unlock --reason`. Das Ereignis `criterion` trägt dann
  `entsperrt: <Grund>`.
- `add`, `edit` und `rm` dürfen der Mensch (`mensch` oder ein Name außerhalb
  des Rosters) und der Orchestrator (`--from orchestrator`). Entsperren
  (`--unlock`) und `confirm` darf nur der Mensch. Alle anderen Agenten aus dem
  Roster (`--from zap`) werden abgewiesen.
- `confirm` gilt nur für manuelle Kriterien und verlangt einen sauberen
  Worktree.
- `handover` verlangt, dass alle Schritt-Kriterien `met` sind; manuelle
  bestätigt der Mensch nach der Übergabe.
- `accept` verlangt beim ersten Anlauf alle Kriterien `met` und einen
  sauberen Worktree. `--force --reason` nimmt trotzdem ab und schreibt das
  Ereignis `accept_forced` (Text: Blockaden, Grund: `--reason`). Ein
  wiederaufgenommener Anlauf prüft nicht erneut.
- Fehler enden wie alle Bedienfehler von heddle mit Exit 1 und
  „Fehler: …“; Maschinen lesen `acceptable` und `blocked_by`.

## `show --json` → `evidence`

```json
{
  "schema": "heddle.evidence/1",
  "ticket": "T-12",
  "status": "review",
  "head": "9f2c1ab4e0d3…",
  "tree_dirty": false,
  "closed": false,
  "acceptable": false,
  "blocked_by": [
    {"reason": "criterion", "criterion": "AC-2", "state": "open",
     "text": "AC-2 offen (nicht bestätigt)"}
  ],
  "criteria": [
    {"id": "AC-1", "text": "Import schreibt nach /movies", "kind": "step",
     "step": "unit", "command": "go test ./internal/import/...", "rev": 1,
     "state": "met", "reason": "Schritt grün",
     "evidence": {"run": 3, "head": "9f2c1ab4e0d3…", "step_state": "pass",
                  "exit": 0, "duration_ms": 8123}},
    {"id": "AC-2", "text": "Logs sind lesbar", "kind": "manual",
     "step": null, "command": null, "rev": 1,
     "state": "open", "reason": "nicht bestätigt", "evidence": null}
  ]
}
```

`blocked_by[].reason` ist `criterion`, `tree_dirty`, `no_worktree` oder
`head_unknown`.
Ohne Kriterien ist `criteria` leer, `acceptable` wahr und `head` `null`
(heddle fragt Git dann nicht). Bei `done` und `dropped` ist `closed` wahr,
nichts blockiert mehr und `show` lässt die Karte weg; die Kriterien selbst
bleiben im Ticket.

## Karte in `show`

```
## Belege

Abnahme · HEAD 9f2c1ab · sauber
────────────────────────────────────────────────────────────────────────
AC-1  Import schreibt nach /movies            ✓ erfüllt   Lauf #3 · exit 0
AC-2  Logs sind lesbar (manuell)              ✗ offen     —
────────────────────────────────────────────────────────────────────────
Abnahme blockiert: AC-2 offen.
```

Keine Zeile ist breiter als 100 Zeichen; Farben braucht sie nicht. Die Karte
ist eine Ableitung, `--json` bleibt die Wahrheit.

## Export (`evidence export`)

```
heddle evidence export ID [--format json|markdown] [--out PFAD | --commit]
```

- JSON ist die Karte aus `show --json` plus `title`, `branch`, `base`,
  `generator` und `generated_at`; lokale Pfade enthält sie nicht. Die
  Spezifikation für Dritte steht in heddle-evidence
  (`spec/evidence-1.md`, mit JSON-Schema).
- `--commit` schreibt nach `.heddle/evidence/ID.json` im Worktree und
  committet nur diese Datei („heddle: Belege für ID“). Ist der Inhalt bis auf
  den Zeitstempel gleich, entsteht kein Commit.

## Code-HEAD

Ein Beleg-Commit darf die Belege nicht entwerten. heddle vergleicht deshalb
überall Code-HEADs: Von einem Commit aus geht es zurück über Commits mit
genau einem Eltern-Commit, die nur Dateien unter `.heddle/evidence/` ändern
(höchstens 20). Das gilt für die Karte (`head`, Lauf-HEADs, Bestätigungen),
für die Gates von `handover` (Checks und Urteil) und für `accept`.
Uncommittete Änderungen unter `.heddle/evidence/` zählen nicht als
`tree_dirty`. Dieselbe Regel wendet der GitHub-Check von heddle-evidence an.

## Nicht enthalten

- Kennzahlen in `heddle report`: Tickets mit vollständigen Belegen, Läufe bis
  zur Abnahme, Anteil erzwungener Abnahmen.
- Übernahme der Checkliste aus dem Body-Abschnitt „## Abnahmekriterien“.
