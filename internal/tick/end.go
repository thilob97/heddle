// Laufende Sessions abgeschlossener Tickets beenden und den Wächter-Zustand
// fortschreiben.
package tick

import (
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/store"
)

// endClosedSessions beendet die Sessions erledigter Tickets in der
// Reihenfolge von `hc ls`.
func endClosedSessions(tickets []*jsonv.Object, live map[string]jsonv.Value,
	order []string, result *Result, dry bool) {
	for _, ticket := range tickets {
		status := ticketText(ticket, "status")
		if status != "done" && status != "dropped" {
			continue
		}
		id := ticketText(ticket, "id")
		for _, name := range ticketTerminals(ticket, live, order) {
			if dry {
				result.add(id + ": geplant: Session " + name + " beenden")
				continue
			}
			if hc.Kill(name) {
				result.add(id + ": Session " + name + " beendet")
			} else {
				result.add(id + ": Session " + name + " ließ sich nicht beenden")
			}
		}
	}
}

// ticketTerminals liefert die Sessions eines Tickets in der Reihenfolge von
// `hc ls`.
func ticketTerminals(ticket *jsonv.Object, live map[string]jsonv.Value,
	order []string) []string {
	tid := strings.ToUpper(ticketText(ticket, "id"))
	if tid == "" {
		return nil
	}
	found := []string{}
	for _, name := range order {
		row, exists := live[name]
		if !exists || !row.IsObject() {
			continue
		}
		labels := row.Obj.GetOr("labels")
		if labels.IsObject() {
			label := labels.Obj.GetOr("heddle.ticket")
			if label.Kind == jsonv.StringKind && strings.ToUpper(label.Text) == tid {
				found = append(found, name)
				continue
			}
		}
		if ticketID, ok := hc.TicketOf(name); ok && ticketID == tid {
			found = append(found, name)
		}
	}
	return found
}

// saveTicket schreibt das Ticket mit aktualisiertem Zeitstempel.
func saveTicket(db *store.DB, tx *store.Tx, ticket *jsonv.Object) error {
	return lifecycle.SaveTicket(db, tx, ticket, true)
}

// alarmStale meldet, ob der letzte Tick zu lange zurückliegt; ein absichtlich
// abgeschalteter Wächter ist nie stale.
func alarmStale(db *store.DB, now int64) (bool, error) {
	raw, found, err := db.MetaValue("last_tick")
	if err != nil {
		return false, err
	}
	_, disabled, err := db.MetaValue("tick_off")
	if err != nil {
		return false, err
	}
	if !found || disabled {
		return false, nil
	}
	last, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return false, nil
	}
	age := now - last
	if age < 0 {
		age = 0
	}
	return age > tickAlarmMS, nil
}

// setLastTick schreibt den Zeitpunkt des letzten Ticks.
func setLastTick(db *store.DB, tx *store.Tx) error {
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	_, err = tx.Exec(
		"INSERT INTO meta(key,value) VALUES (?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value",
		"last_tick", strconv.FormatInt(now, 10))
	return err
}
