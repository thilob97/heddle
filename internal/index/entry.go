// Der Eintrag fürs Lesemodell `index`, wie ihn fablib.index.entry liefert.
package index

import (
	"strings"

	"github.com/thilob97/heddle/internal/pyjson"
)

// Entry baut einen Ticket-Eintrag; `waits` kommt aus Waits.
func Entry(ticket, waits *pyjson.Object, team, fabric string) *pyjson.Object {
	comments := asArray(field(ticket, "comments"))
	var last *pyjson.Object
	if len(comments) > 0 {
		last = asObject(comments[len(comments)-1])
	}
	var lastComment any
	if last != nil {
		lastComment = pyjson.New().
			Set("author", field(last, "author")).
			Set("at", field(last, "at")).
			Set("text", pySlice(field(last, "text"), 500)).
			Set("mentions", listOrEmpty(field(last, "mentions")))
	}
	sessions := pyjson.Array{}
	for _, value := range asArray(field(ticket, "sessions")) {
		session := asObject(value)
		sessions = append(sessions, pyjson.New().
			Set("agent", field(session, "agent")).
			Set("name", field(session, "name")).
			Set("terminal", field(session, "terminal")))
	}
	return pyjson.New().
		Set("id", field(ticket, "id")).
		Set("title", field(ticket, "title")).
		Set("status", field(ticket, "status")).
		Set("parent", field(ticket, "parent")).
		Set("assignee", field(ticket, "assignee")).
		Set("repo", field(ticket, "repo")).
		Set("branch", field(ticket, "branch")).
		Set("updated_at", field(ticket, "updated_at")).
		Set("comment_count", len(comments)).
		Set("waiting", listOrEmpty(field(ticket, "waiting"))).
		Set("blocked_by", listOrEmpty(field(ticket, "blocked_by"))).
		Set("checks", stateOf(fieldObject(ticket, "checks"))).
		Set("verdict", stateOf(fieldObject(ticket, "verdict"))).
		Set("stall", stallEntry(ticket)).
		Set("last_comment", lastComment).
		Set("sessions", sessions).
		Set("team", team).
		Set("fabric", fabric).
		Set("max_cost", field(ticket, "max_cost")).
		Set("cost", costSnapshot(ticket)).
		Set("waits", waits)
}

// listOrEmpty entspricht `list(value or [])`: Listen bleiben, Texte werden zu
// Zeichen, Objekte zu Schlüsseln, leere Werte zu einer leeren Liste.
func listOrEmpty(value any) pyjson.Array {
	items := pyjson.Array{}
	if !truthy(value) {
		return items
	}
	switch typed := value.(type) {
	case pyjson.Array:
		return typed
	case []any:
		return pyjson.Array(typed)
	case string:
		for _, runeValue := range typed {
			items = append(items, string(runeValue))
		}
		return items
	case *pyjson.Object:
		for _, key := range typed.Keys() {
			items = append(items, key)
		}
		return items
	}
	return items
}

func stateOf(object *pyjson.Object) any {
	if object == nil {
		return nil
	}
	return field(object, "state")
}

// stallEntry entspricht index._stall_entry: nur offene Arbeitsstufen tragen
// einen Stillstand.
func stallEntry(ticket *pyjson.Object) any {
	status := pyStr(field(ticket, "status"))
	if status != "todo" && status != "doing" {
		return nil
	}
	stall := fieldObject(ticket, "stall")
	if stall == nil {
		return nil
	}
	return pyjson.New().
		Set("rule", field(stall, "rule")).
		Set("since", field(stall, "since")).
		Set("attempts", field(stall, "attempts")).
		Set("attention", truthy(field(stall, "attention"))).
		Set("reason", orDefault(field(stall, "reason"), ""))
}

// costSnapshot entspricht index._cost_snapshot: Kosten je Agent aus den
// Sessions.
func costSnapshot(ticket *pyjson.Object) *pyjson.Object {
	raw := fieldObject(ticket, "cost")
	if raw == nil {
		raw = pyjson.New()
	}
	agents := pyjson.New()
	for _, value := range asArray(field(raw, "sessions")) {
		session := asObject(value)
		if session == nil {
			continue
		}
		name := strings.TrimSpace(strOrEmpty(field(session, "agent")))
		if name == "" {
			continue
		}
		number, ok := toFloatOrZero(field(session, "cost"))
		if !ok {
			continue
		}
		current := 0.0
		if previous, ok := agents.Get(name); ok {
			current, _ = toFloat(previous)
		}
		agents.Set(name, round6(current+number))
	}
	return pyjson.New().
		Set("currency", orDefault(field(raw, "currency"), "USD")).
		Set("total", floatOr0(field(raw, "total"))).
		Set("today", floatOr0(field(raw, "today"))).
		Set("agents", agents)
}

func toFloatOrZero(value any) (float64, bool) {
	if !truthy(value) {
		return 0, true
	}
	return toFloat(value)
}
