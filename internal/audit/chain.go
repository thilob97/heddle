// Package audit exportiert das Ledger für Dritte (`heddle.audit/1`) und
// verkettet dabei alle Ereignisse mit SHA-256. Das Ereignislog ist nur
// anhängend; jede nachträgliche Änderung an einem Ereignis ändert alle
// folgenden Glieder der Kette und fällt bei `audit verify` auf.
//
// Kanonische Form eines Ereignisses (auch im Validator von heddle-evidence
// umgesetzt, docs/contract/audit.md):
//
//	{"id":7,"at":1765700000000,"kind":"accept","ticket":"T-1","actor":"mensch","target":null,"text":"…","reason":null}
//
// Feste Schlüsselreihenfolge, keine Leerzeichen, Zahlen ganzzahlig, fehlende
// Werte als null. Strings maskieren nur `"`, `\`, und Steuerzeichen < 0x20
// (\n, \r, \t als Kürzel, sonst \u00XX); alles andere bleibt UTF-8.
//
//	hash_i = hex(sha256(hash_{i-1} + "\n" + kanonisch_i)), hash_0 = 64 × "0"
package audit

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/store"
)

// Genesis ist der Vorgänger des ersten Ereignisses.
var Genesis = strings.Repeat("0", 64)

// Event ist eine Zeile des Ereignislogs mit ihrem Kettenglied.
type Event struct {
	ID     int64
	At     sql.NullInt64
	Kind   sql.NullString
	Ticket sql.NullString
	Actor  sql.NullString
	Target sql.NullString
	Text   sql.NullString
	Reason sql.NullString
	Prev   string
	Hash   string
}

// Canonical ist die kanonische Form, über die gehasht wird.
func (e Event) Canonical() string {
	var b strings.Builder
	b.WriteString(`{"id":`)
	b.WriteString(strconv.FormatInt(e.ID, 10))
	b.WriteString(`,"at":`)
	if e.At.Valid {
		b.WriteString(strconv.FormatInt(e.At.Int64, 10))
	} else {
		b.WriteString("null")
	}
	for _, field := range []struct {
		key   string
		value sql.NullString
	}{
		{"kind", e.Kind}, {"ticket", e.Ticket}, {"actor", e.Actor},
		{"target", e.Target}, {"text", e.Text}, {"reason", e.Reason},
	} {
		b.WriteString(`,"` + field.key + `":`)
		if field.value.Valid {
			writeCanonicalString(&b, field.value.String)
		} else {
			b.WriteString("null")
		}
	}
	b.WriteString("}")
	return b.String()
}

func writeCanonicalString(b *strings.Builder, text string) {
	b.WriteByte('"')
	for _, r := range text {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20:
			fmt.Fprintf(b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}

// Link berechnet das Kettenglied eines Ereignisses aus seinem Vorgänger.
func Link(prev string, event Event) string {
	sum := sha256.Sum256([]byte(prev + "\n" + event.Canonical()))
	return hex.EncodeToString(sum[:])
}

// Chain liest alle Ereignisse in Reihenfolge und verkettet sie.
func Chain(db *store.DB) ([]Event, error) {
	rows, err := db.SQL.Query(
		"SELECT id,at,kind,ticket,actor,target,text,reason FROM events ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	prev := Genesis
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.At, &e.Kind, &e.Ticket, &e.Actor,
			&e.Target, &e.Text, &e.Reason); err != nil {
			return nil, err
		}
		e.Prev = prev
		e.Hash = Link(prev, e)
		prev = e.Hash
		out = append(out, e)
	}
	return out, rows.Err()
}
