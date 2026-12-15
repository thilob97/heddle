# Positionierung: heddle als Nachweis-Schicht für Agenten-Arbeit

Stand: Dezember 2026 · Status: beschlossen, Meilensteine 1–3 umgesetzt

## Kurzfassung

heddle ist heute ein vollständiges Werkzeug für die eigene Agenten-Arbeit:
Tickets, Orchestrator, Runner, Autopilot, Teams, Lehren, Kosten und vier
Oberflächen (CLI, TUI, Herdr, VS Code). Als Gesamtpaket am offenen Markt hat
es wenig Chancen. Der Kern, den es sonst kaum gibt, ist der **Nachweis zur
Abnahme**: Kriterien, die vor dem Start feststehen, Belege, die an einen
bestimmten Commit gebunden sind, und ein Ledger, an dem nichts nachträglich
geändert wird.

Beschluss: Diesen Kern als eigenständige, runner-unabhängige Schicht
herauslösen – **heddle-evidence**: offenes Format `heddle.evidence/1`,
GitHub-Check mit Abnahme-Karte, Prüfung von Audit-Exporten. Englisch zuerst.
Alles andere bleibt Eigenbedarf und wird nicht als Produkt vermarktet.

## Namen

| Gruppe | Repo | Rolle |
|---|---|---|
| Kern | `heddle` | CLI, Ablage, Workflows; einzige Quelle der Daten |
| Oberflächen | `heddle-tui`, `heddle-herdr`, `heddle-vscode` | zeigen die Ablage, nur über die CLI |
| Integrationen | `heddle-evidence` | tragen Ergebnisse nach außen; laufen ohne Ablage |

„heddle-core“ entfällt: Der Kern heißt schon `heddle`, ein zweiter Name
dafür würde verwirren.

## Ausgangslage

**Der Engpass hat sich verschoben.** Agenten schreiben mehr Code, als Teams
prüfen können. In der LeadDev-Umfrage 2026 nennen 45 % die Review-Kapazität
als größten Engpass; nur 14 % haben klar definierte und einheitlich
angewandte Standards für das Review von KI-Code.

**Der Markt für Agenten-Boards schrumpft.** Werkzeuge, die Agenten parallel
starten und Diffs zeigen, sind 2026 reihenweise eingestellt, umbenannt oder
übernommen worden. Das Starten und Beobachten von Agenten ist kein
Unterscheidungsmerkmal mehr.

**Die Plattformen ziehen nach.** GitHub baut mit Agent HQ eine zentrale
Steuerung für Agenten mit Zugriffsregeln, Audit-Logs und Branch-Regeln.
Gegen diese Reichweite tritt ein Einzelprojekt nicht an – es kann sich aber
anschließen.

## Was heddle anders macht

| Frage bei der Abnahme | Übliche Antwort | heddle |
|---|---|---|
| Was sollte erreicht werden? | Ticket-Text, nachträglich interpretiert | Kriterien `AC-n`, vor dem Dispatch festgelegt, danach eingefroren |
| Ist es erreicht? | „CI ist grün“ | Pro Kriterium ein Prüfschritt, an Commit und Kommando gebunden |
| Gilt der Beleg noch? | Unklar nach weiteren Commits | Zustand `stale`, sobald HEAD, Kommando oder Arbeitsbaum abweichen |
| Wer hat entschieden? | Merge-Button | Menschliche Bestätigung mit Commit; erzwungene Abnahme nur mit Begründung im Ledger |

Diese Punkte sind bereits umgesetzt (`heddle criterion`, `show --json` →
`evidence`, `accept --force --reason`, Gate bei `dispatch`). Was fehlt, ist
der Weg aus dem lokalen Ledger dorthin, wo andere die Abnahme sehen.

## Zielgruppe

1. **Teams mit Nachweispflicht:** regulierte Branchen (Finanzen, Medizin,
   öffentliche Hand), in denen Änderungen nachvollziehbar abgenommen werden
   müssen.
2. **Agenturen und Dienstleister,** die Kunden belegen müssen, dass vereinbarte
   Kriterien erfüllt sind.
3. **Einzelentwickler mit vielen Agenten** – als Einstieg und Multiplikator,
   nicht als zahlende Kernzielgruppe.

Nicht Zielgruppe: Teams, die nur schneller mehr Agenten starten wollen.

## Abgrenzung

- **Kein weiteres Agenten-Board.** Runner, Autopilot und Teams bleiben im Repo,
  werden gepflegt, aber nicht beworben.
- **Runner-unabhängig.** Belege können aus jedem Prüflauf kommen: heddle-Runner,
  Claude Code, Cursor, Codex, GitHub Actions.
- **Ergänzung zu Plattformen.** heddle liefert Kriterien und Belege; GitHub
  liefert Branch-Regeln und Merge. Der Check ist die Schnittstelle.

## Roadmap

### Meilenstein 1 – Abnahme-Karte im Pull Request ✅

Ziel: Ein PR zeigt pro Kriterium Zustand, Beleg und Commit, und ein
Required Check blockiert den Merge, solange die Karte nicht abnehmbar ist.

- `heddle evidence export <ticket> --format json|markdown` – Karte als
  stabiles JSON (`heddle.evidence/1`) und als Markdown für PR-Kommentare.
- GitHub Action `thilob97/heddle-evidence`: liest die Karte aus dem
  PR-HEAD (`.heddle/evidence/T-12.json`), prüft, dass sie zum Code des PRs
  gehört, schreibt die Job-Zusammenfassung und genau einen PR-Kommentar; der
  Job ist der Required Check. `heddle evidence export --commit` legt die
  Datei ab, ohne die Belege zu entwerten (Code-HEAD).
- Zuordnung PR ↔ Ticket über Branch-Namen (`T-123-…`) oder Trailer
  `Heddle-Ticket: T-123`.
- Abnahmekriterium: Ein Beispiel-Repo, in dem ein PR mit einem `missed`-Kriterium
  nicht gemergt werden kann und nach erneutem Prüflauf freigegeben wird.

### Meilenstein 2 – Offenes Format ✅

- `docs/contract/evidence.md` zu einer eigenständigen Spezifikation ausbauen:
  JSON-Schema, Versionierung, Beispiele, Regeln für `stale`.
- Belege von außen: `heddle-evidence check --junit STEP=DATEI` entscheidet
  Schritt-Kriterien aus JUnit-Berichten, `--rerun` führt die festgehaltenen
  Kommandos in der CI erneut aus.
- Referenz-Validator, den andere Werkzeuge ohne heddle nutzen können.

### Meilenstein 3 – Audit-Export ✅

- `heddle audit export --since … --format json|markdown|pdf`: pro Ticket
  Kriterien, Belege, Bestätigungen und erzwungene Abnahmen mit Begründung.
- SHA-256-Kette über alle Ereignisse und Prüfsumme über die Datei;
  `heddle audit verify` prüft gegen die Ablage, `heddle-evidence validate`
  ohne Ablage.

### Querschnitt: Englisch zuerst

- Meldungen, Hilfe und Doku auf Englisch; Deutsch als zweite Sprache über
  eine Übersetzungstabelle.
- Reihenfolge: Nachweis-Befehle und README zuerst, der Rest später.

## Was wir dafür liegen lassen

- Neue Funktionen für Runner, Autopilot, Teams und Kosten.
- Funktionsgleichheit über alle vier Oberflächen. Neue Nachweis-Funktionen
  kommen zuerst in CLI und GitHub-Check; TUI, Herdr und VS Code folgen nur bei
  Bedarf.

## Woran wir merken, ob es trägt

- Nach Meilenstein 1: mindestens fünf fremde Repos nutzen den Check.
- Rückmeldungen aus mindestens zwei Teams mit Nachweispflicht, ob die
  Abnahme-Karte ihren Audit-Anforderungen genügt.
- Wenn beides nach drei Monaten ausbleibt: heddle bleibt Eigenwerkzeug, und
  das ist auch in Ordnung.

## Offene Fragen

- Lizenz und Modell: Open Source für Format und Check; bezahlt allenfalls ein
  gehosteter Audit-Export?
- Wo liegen die Belege im CI-Fall – im Repo, als Artefakt oder in einem
  eigenen Branch?
