// Agenten-Sessions eines Tickets beenden, wie cli._end_sessions.
package ops

import (
	"strings"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// liveTerminals entspricht hc.live samt Reihenfolge von `hc ls`.
func liveTerminals() ([]string, map[string]pyjson.Value) {
	rows, err := hc.Ls(false)
	names := []string{}
	live := map[string]pyjson.Value{}
	if err != nil {
		return names, live
	}
	for _, row := range rows {
		if !row.IsObject() {
			continue
		}
		name := row.Obj.GetOr("name")
		if !name.Truthy() {
			continue
		}
		if row.Obj.GetOr("state").Kind != pyjson.StringKind ||
			row.Obj.GetOr("state").Text != "live" {
			continue
		}
		text, err := name.PyStr()
		if err != nil {
			continue
		}
		names = append(names, text)
		live[text] = row
	}
	return names, live
}

// ticketTerminals entspricht agents.ticket_terminals: Live-Terminals eines
// Tickets per `heddle.ticket`-Label oder Namensschema, in `hc ls`-Reihenfolge.
func ticketTerminals(ticket *pyjson.Object, names []string, live map[string]pyjson.Value) []string {
	tidValue, _ := ticket.Get("id")
	tid := strings.ToUpper(pyText(tidValue))
	found := []string{}
	if tid == "" {
		return found
	}
	for _, name := range names {
		row := live[name]
		if row.IsObject() {
			labels := row.Obj.GetOr("labels")
			if labels.IsObject() {
				if labelled := labels.Obj.GetOr("heddle.ticket"); labelled.Truthy() &&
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

// EndSessions entspricht cli._end_sessions: alle Sessions des Tickets
// beenden und die Kosten fortschreiben.
func EndSessions(db *store.DB, ticket *pyjson.Object) ([]string, error) {
	names, live := liveTerminals()
	ended := []string{}
	done := map[string]bool{}
	raw, _ := ticket.Get("sessions")
	if sessions, ok := raw.(pyjson.Array); ok {
		for _, value := range sessions {
			session, ok := value.(*pyjson.Object)
			if !ok {
				continue
			}
			sessionName := ""
			if stored, ok := session.Get("name"); ok {
				sessionName = pyText(stored)
			}
			targets := []string{}
			for _, key := range []string{"terminal", "name"} {
				if stored, ok := session.Get(key); ok {
					if target := pyText(stored); target != "" && !containsString(targets, target) {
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
	if array, ok := value.(pyjson.Array); ok {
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
