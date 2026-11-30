// Agenten-Sessions eines Tickets beenden.
package ops

import (
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// liveTerminals liefert die Namen laufender Terminals in `hc ls`-Reihenfolge
// samt ihren Zeilen.
func liveTerminals() ([]string, map[string]jsonv.Value) {
	rows, err := hc.Ls(false)
	names := []string{}
	live := map[string]jsonv.Value{}
	if err != nil {
		return names, live
	}
	for _, row := range rows {
		if !row.IsObject() {
			continue
		}
		name := row.Obj.GetOr("name")
		if !name.IsTruthy() {
			continue
		}
		if row.Obj.GetOr("state").Kind != jsonv.StringKind ||
			row.Obj.GetOr("state").Text != "live" {
			continue
		}
		text, err := name.ScalarText()
		if err != nil {
			continue
		}
		names = append(names, text)
		live[text] = row
	}
	return names, live
}

// ticketTerminals liefert die Live-Terminals eines Tickets per
// `heddle.ticket`-Label oder Namensschema, in `hc ls`-Reihenfolge.
func ticketTerminals(ticket *jsonv.Object, names []string, live map[string]jsonv.Value) []string {
	tidValue, _ := ticket.Get("id")
	tid := strings.ToUpper(textValue(tidValue))
	found := []string{}
	if tid == "" {
		return found
	}
	for _, name := range names {
		row := live[name]
		if row.IsObject() {
			labels := row.Obj.GetOr("labels")
			if labels.IsObject() {
				if labelled := labels.Obj.GetOr("heddle.ticket"); labelled.IsTruthy() &&
					strings.ToUpper(labelled.Text) == tid {
					found = append(found, name)
					continue
				}
			}
		}
		if ticketID, ok := hc.TicketOf(name); ok && ticketID == tid {
			found = append(found, name)
		}
	}
	return found
}

// EndSessions beendet alle Sessions des Tickets und schreibt die Kosten fort.
func EndSessions(db *store.DB, ticket *jsonv.Object) ([]string, error) {
	names, live := liveTerminals()
	ended := []string{}
	done := map[string]bool{}
	raw, _ := ticket.Get("sessions")
	if sessions, ok := raw.(jsonv.Array); ok {
		for _, value := range sessions {
			session, ok := value.(*jsonv.Object)
			if !ok {
				continue
			}
			sessionName := ""
			if stored, ok := session.Get("name"); ok {
				sessionName = textValue(stored)
			}
			targets := []string{}
			for _, key := range []string{"terminal", "name"} {
				if stored, ok := session.Get(key); ok {
					if target := textValue(stored); target != "" && !containsString(targets, target) {
						targets = append(targets, target)
					}
				}
			}
			for _, target := range targets {
				if hc.Kill(target) {
					ended = append(ended, target)
					break
				}
			}
			if sessionName != "" {
				done[sessionName] = true
			}
		}
	}
	for _, name := range ticketTerminals(ticket, names, live) {
		if done[name] {
			continue
		}
		if hc.Kill(name) {
			ended = append(ended, name)
		}
	}
	if len(arrayOfAny(raw)) > 0 {
		now, err := clock.NowMS()
		if err != nil {
			return nil, err
		}
		ticket.Set("cost", index.Collect(ticket, now))
	}
	return ended, nil
}

func arrayOfAny(value any) []any {
	if array, ok := value.(jsonv.Array); ok {
		return []any(array)
	}
	return nil
}

func containsString(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}
