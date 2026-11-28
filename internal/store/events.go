// Ereignislog: nur anhängen, wie fablib/events.py samt store.event_append.
package store

import (
	"errors"

	"github.com/thilob97/heddle/internal/clock"
)

// EventKindConfig ist die Art des Ereignisses, das jede Roster-Änderung
// schreibt.
const EventKindConfig = "config"

// EventKinds sind die Ereignisarten aus events.KINDS. Unbekannte Arten lehnt
// die Python-CLI mit ValueError ab; heddle schreibt sie gar nicht erst.
var EventKinds = map[string]bool{
	"created": true, "edited": true, "status": true, "assigned": true,
	"comment": true, "wake": true, "dispatch": true, "verify": true,
	"verdict": true, "handover": true, "accept": true, "accept_noop": true,
	"reject": true, "drop": true, "orchestrator": true, "config": true,
	"tick": true, "pr": true, "lesson": true, "flow": true, "decision": true,
	"session_ended": true,
}

// AppendEvent entspricht events.append: Art prüfen, dann die Zeile mit
// `at = now_ms()` einfügen. Ein Ereignis zählt `meta.rev` nicht hoch; das
// erledigt erst das Lesemodell am Ende der Transaktion.
func (db *DB) AppendEvent(tx *Tx, kind, ticket, actor, target, text, reason string) error {
	if !EventKinds[kind] {
		return errors.New("unbekanntes Ereignis: " + kind)
	}
	at, err := clock.NowMS()
	if err != nil {
		return err
	}
	return insertEvent(tx, at, kind, ticket, actor, target, text, reason)
}

// insertEvent fügt die Zeile ein.
func insertEvent(tx *Tx, at int64, kind, ticket, actor, target, text, reason string) error {
	_, err := tx.Exec(
		"INSERT INTO events(at,kind,ticket,actor,target,text,reason) "+
			"VALUES (?,?,?,?,?,?,?)",
		at, kind, ticket, actor, target, text, reason)
	return err
}

// EventRowsSince liefert die Ereignisse ab Position `mark`; Tests lesen damit
// nur die neuen Zeilen.
func (db *DB) EventRowsSince(mark int) ([]Event, error) {
	rows, err := db.SQL.Query(
		"SELECT at,kind,ticket,actor,target,text,reason FROM events ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.At, &event.Kind, &event.Ticket, &event.Actor,
			&event.Target, &event.Text, &event.Reason); err != nil {
			return nil, err
		}
		out = append(out, event)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if mark < 0 {
		mark = 0
	}
	if mark > len(out) {
		mark = len(out)
	}
	return out[mark:], nil
}
