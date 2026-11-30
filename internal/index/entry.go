// Der Eintrag fürs Lesemodell `index`: ein Ticket mit Team, Fabric, Kosten
// und Liegezeiten.
package index

import (
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
)

// Entry baut einen Ticket-Eintrag; `waits` kommt aus Waits.
func Entry(ticket, waits *jsonv.Object, team, fabric string) *jsonv.Object {
	comments := asArray(field(ticket, "comments"))
	var last *jsonv.Object
	if len(comments) > 0 {
		last = asObject(comments[len(comments)-1])
	}
	var lastComment any
	if last != nil {
		lastComment = jsonv.New().
			Set("author", field(last, "author")).
			Set("at", field(last, "at")).
			Set("text", textSlice(field(last, "text"), 500)).
			Set("mentions", listOrEmpty(field(last, "mentions")))
	}
	sessions := jsonv.Array{}
	for _, value := range asArray(field(ticket, "sessions")) {
		session := asObject(value)
		sessions = append(sessions, jsonv.New().
			Set("agent", field(session, "agent")).
			Set("name", field(session, "name")).
			Set("terminal", field(session, "terminal")))
	}
	return jsonv.New().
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

// listOrEmpty lässt Listen stehen; Texte werden zu Zeichen, Objekte zu
// Schlüsseln, leere Werte zur leeren Liste.
func listOrEmpty(value any) jsonv.Array {
	items := jsonv.Array{}
	if !isTruthy(value) {
		return items
	}
	switch typed := value.(type) {
	case jsonv.Array:
		return typed
	case []any:
		return jsonv.Array(typed)
	case string:
		for _, runeValue := range typed {
			items = append(items, string(runeValue))
		}
		return items
	case *jsonv.Object:
		for _, key := range typed.Keys() {
			items = append(items, key)
		}
		return items
	}
	return items
}

func stateOf(object *jsonv.Object) any {
	if object == nil {
		return nil
	}
	return field(object, "state")
}

// stallEntry liefert den Stillstand nur für offene Arbeitsstufen.
func stallEntry(ticket *jsonv.Object) any {
	status := formatText(field(ticket, "status"))
	if status != "todo" && status != "doing" {
		return nil
	}
	stall := fieldObject(ticket, "stall")
	if stall == nil {
		return nil
	}
	return jsonv.New().
		Set("rule", field(stall, "rule")).
		Set("since", field(stall, "since")).
		Set("attempts", field(stall, "attempts")).
		Set("attention", isTruthy(field(stall, "attention"))).
		Set("reason", orDefault(field(stall, "reason"), ""))
}

// costSnapshot liefert die Kosten je Agent aus den Sessions.
func costSnapshot(ticket *jsonv.Object) *jsonv.Object {
	raw := fieldObject(ticket, "cost")
	if raw == nil {
		raw = jsonv.New()
	}
	agents := jsonv.New()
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
	return jsonv.New().
		Set("currency", orDefault(field(raw, "currency"), "USD")).
		Set("total", floatOrZero(field(raw, "total"))).
		Set("today", floatOrZero(field(raw, "today"))).
		Set("agents", agents)
}

func toFloatOrZero(value any) (float64, bool) {
	if !isTruthy(value) {
		return 0, true
	}
	return toFloat(value)
}
