# Audit-Export (`heddle.audit/1`)

```
heddle audit export [--ticket IDS] [--since JJJJ-MM-TT] [--format json|markdown|pdf] [--out PFAD]
heddle audit verify DATEI
```

Der Export enthält je Ticket die Abnahmekriterien in Ablageform (wer sie
festgelegt hat, Fassung, Bestätigungen), die Belegkarte offener Tickets,
jede erzwungene Abnahme mit Grund und den vollständigen Verlauf. Die
Übersicht zählt abgenommene Tickets, davon solche mit Kriterien und ohne
Erzwingen, und erzwungene Abnahmen.

- `--ticket T-1,T-4` wählt Tickets aus; `--since` nimmt nur Tickets mit einem
  Ereignis ab diesem Tag (UTC). Der Verlauf eines gewählten Tickets ist immer
  vollständig.
- `markdown` und `pdf` sind lesbare Berichte (PDF: A4, ohne Abhängigkeiten,
  braucht `--out`). Nur JSON trägt Prüfsumme und Kette.

## Kette und Prüfsumme

Das Ereignislog ist nur anhängend. Der Export verkettet **alle** Ereignisse
der Ablage nach `id`:

```
hash_0 = 64 × "0"
hash_i = hex(sha256(hash_{i-1} + "\n" + kanonisch(ereignis_i)))
```

Jedes exportierte Ereignis trägt `prev` und `hash`; `ledger.head` ist der
Kettenkopf zum Exportzeitpunkt, `ledger.last_id` das letzte Ereignis.
`digest` (letztes Feld, eigene Zeile) ist SHA-256 über die exakten Bytes der
Datei mit leerem `digest`.

Die kanonische Form, ein Testvektor und alle Felder stehen in der
Spezifikation `spec/audit-1.md` von heddle-evidence; `internal/audit` und der
Validator dort pinnen denselben Vektor.

## `audit verify`

Prüft die Prüfsumme der Datei, jedes Kettenglied, berechnet die Kette der
Ablage bis `last_id` neu und vergleicht Kopf und jedes exportierte Ereignis.
Neue Ereignisse seit dem Export sind in Ordnung und werden gezählt. Jede
Abweichung endet mit Exit 1 und „Audit-Export ungültig: …“.

Ohne Ablage prüft `heddle-evidence validate DATEI` Prüfsumme und
Kettenglieder.

Die Kette macht Änderungen sichtbar, nicht unmöglich: Wer die Ablage
beschreiben kann, kann auch neu exportieren. Exporte (oder nur
`ledger.head`) gehören deshalb an einen Ort, den der Besitzer der Ablage
nicht umschreibt.
