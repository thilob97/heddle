// Kleine Helfer des Ticks, mit denselben Regeln wie fablib/tick.py.
package tick

import (
	"errors"
	"strconv"
	"strings"
	"unicode"

	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

// ticketText liest `ticket[key]` als Text; alles andere wird leer.
func ticketText(ticket *pyjson.Object, key string) string {
	value, _ := ticket.Get(key)
	text, _ := value.(string)
	return text
}

// objectValue entspricht `obj.get(key)` für geordnete Objekte.
func objectValue(object *pyjson.Object, key string) any {
	if object == nil {
		return nil
	}
	value, _ := object.Get(key)
	return value
}

// objectText entspricht `obj.get(key) or ""` für Textfelder.
func objectText(object *pyjson.Object, key string) string {
	if object == nil {
		return ""
	}
	value, _ := object.Get(key)
	text, _ := value.(string)
	return text
}

// pyInt64 entspricht `int(value or 0)` für Zähler aus Tickets.
func pyInt64(value any) int64 {
	switch typed := value.(type) {
	case nil:
		return 0
	case int64:
		return typed
	case int:
		return int64(typed)
	case float64:
		return int64(typed)
	case bool:
		if typed {
			return 1
		}
		return 0
	case string:
		number, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0
		}
		return number
	}
	return 0
}

// intValue liest einen Zähler aus einem Objekt.
func intValue(object *pyjson.Object, key string) int64 {
	if object == nil {
		return 0
	}
	value, _ := object.Get(key)
	return pyInt64(value)
}

// pyFloat entspricht Pythons float() für Zahlen und Text.
func pyFloat(value any) (float64, bool) {
	switch typed := value.(type) {
	case nil:
		return 0, false
	case int64:
		return float64(typed), true
	case int:
		return float64(typed), true
	case float64:
		return typed, true
	case bool:
		if typed {
			return 1, true
		}
		return 0, true
	case string:
		number, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return 0, false
		}
		return number, true
	}
	return 0, false
}

// pyTruthy entspricht Pythons Wahrheitswert.
func pyTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case int64:
		return typed != 0
	case int:
		return typed != 0
	case float64:
		return typed != 0
	case pyjson.Array:
		return len(typed) > 0
	case []any:
		return len(typed) > 0
	case *pyjson.Object:
		return typed != nil && typed.Len() > 0
	}
	return true
}

// arrayOf entspricht `value or []` für Listen.
func arrayOf(value any) []any {
	switch typed := value.(type) {
	case pyjson.Array:
		return typed
	case []any:
		return typed
	}
	return nil
}

// contains meldet, ob eine Zeichenkette in der Liste steht.
func contains(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

// containsString ist ein sprechender Alias für contains.
func containsString(items []string, wanted string) bool { return contains(items, wanted) }

// stallOf entspricht `ticket.get("stall")`, wenn es ein Objekt mit Regel ist.
func stallOf(ticket *pyjson.Object) *pyjson.Object {
	value, _ := ticket.Get("stall")
	stall, ok := value.(*pyjson.Object)
	if !ok || !pyTruthy(objectValue(stall, "rule")) {
		return nil
	}
	return stall
}

// stallText liest ein Textfeld des Stillstands.
func stallText(stall *pyjson.Object, key string) string {
	return objectText(stall, key)
}

// waiting entspricht `ticket.get("waiting") or []`.
func waiting(ticket *pyjson.Object) []string {
	value, _ := ticket.Get("waiting")
	out := []string{}
	for _, item := range arrayOf(value) {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// assignee entspricht `str(ticket.get("assignee") or "").strip().lower()`.
func assignee(ticket *pyjson.Object) string {
	value, _ := ticket.Get("assignee")
	text, _ := value.(string)
	return strings.ToLower(strings.TrimSpace(text))
}

// liveSession entspricht tick._live_session.
func liveSession(ticket *pyjson.Object, live map[string]pyjson.Value) bool {
	value, _ := ticket.Get("sessions")
	for _, item := range arrayOf(value) {
		session, ok := item.(*pyjson.Object)
		if !ok {
			continue
		}
		if _, exists := live[objectText(session, "name")]; exists {
			return true
		}
	}
	return false
}

// workingSession entspricht tick._working_session.
func workingSession(ticket *pyjson.Object, live map[string]pyjson.Value) bool {
	value, _ := ticket.Get("sessions")
	for _, item := range arrayOf(value) {
		session, ok := item.(*pyjson.Object)
		if !ok {
			continue
		}
		row, exists := live[objectText(session, "name")]
		if exists && wakeBusy(row) {
			return true
		}
	}
	return false
}

// wakeBusy entspricht agents.busy über den geordneten Roster-Wert.
func wakeBusy(row pyjson.Value) bool {
	return wake.Busy(row)
}

// lastActivity entspricht tick._last_activity.
func lastActivity(ticket *pyjson.Object, live map[string]pyjson.Value) int64 {
	updated, _ := ticket.Get("updated_at")
	stamps := []int64{pyInt64(updated)}
	comments, _ := ticket.Get("comments")
	for _, item := range arrayOf(comments) {
		comment, ok := item.(*pyjson.Object)
		if !ok {
			continue
		}
		at, _ := comment.Get("at")
		stamps = append(stamps, pyInt64(at))
	}
	sessions, _ := ticket.Get("sessions")
	for _, item := range arrayOf(sessions) {
		session, ok := item.(*pyjson.Object)
		if !ok {
			continue
		}
		if _, exists := live[objectText(session, "name")]; !exists {
			continue
		}
		started, _ := session.Get("started_at")
		stamps = append(stamps, pyInt64(started))
	}
	best := stamps[0]
	for _, stamp := range stamps[1:] {
		if stamp > best {
			best = stamp
		}
	}
	return best
}

// stamp entspricht tick._stamp.
func stamp(ticket *pyjson.Object) int64 {
	updated, _ := ticket.Get("updated_at")
	created, _ := ticket.Get("created_at")
	if value := pyInt64(updated); value != 0 {
		return value
	}
	return pyInt64(created)
}

// lastEntry entspricht tick._last_entry.
func lastEntry(ticket *pyjson.Object) string {
	comments, _ := ticket.Get("comments")
	list := arrayOf(comments)
	if len(list) == 0 {
		return "keine Kommentare"
	}
	last, ok := list[len(list)-1].(*pyjson.Object)
	if !ok {
		return "?: „“"
	}
	author := objectText(last, "author")
	if author == "" {
		author = "?"
	}
	return author + ": „" + snippet(objectText(last, "text")) + "“"
}

// snippet entspricht tick._snippet: Leerraum zusammenfassen, dann kürzen.
func snippet(text string) string {
	joined := strings.Join(strings.FieldsFunc(text, pythonSpace), " ")
	runes := []rune(joined)
	if len(runes) > 120 {
		return string(runes[:120])
	}
	return joined
}

// pythonSpace ist Pythons str.isspace für die Leerraum-Zusammenfassung.
func pythonSpace(runeValue rune) bool {
	switch {
	case runeValue >= 0x09 && runeValue <= 0x0d:
		return true
	case runeValue >= 0x1c && runeValue <= 0x20:
		return true
	case runeValue == 0x85, runeValue == 0xa0:
		return true
	case runeValue == 0x1680, runeValue == 0x2028, runeValue == 0x2029,
		runeValue == 0x202f, runeValue == 0x205f, runeValue == 0x3000:
		return true
	case runeValue >= 0x2000 && runeValue <= 0x200a:
		return true
	}
	return unicode.IsSpace(runeValue)
}

// mins entspricht tick._mins.
func mins(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	return strconv.FormatInt(ms/minute, 10) + " Min."
}

// line entspricht tick._line.
func line(ticket *pyjson.Object, number int, rule, text, reason string) string {
	return ticketText(ticket, "id") + ": Regel " + strconv.Itoa(number) + " (" + rule +
		"): " + text + " – " + reason
}

// eventReason entspricht tick._event_reason.
func eventReason(number int, rule, reason string) string {
	return "Regel " + strconv.Itoa(number) + " (" + rule + "): " + reason
}

// displayValue entspricht dem F-String über Pythons None-Ergebnis.
func displayValue(result string) string {
	if result == "" {
		return "None"
	}
	return result
}

// fault meldet die Fehler, die die Python-CLI als FabError/HcError fängt.
func fault(err error) bool {
	var user store.UserError
	if errors.As(err, &user) {
		return true
	}
	var reported *roster.Error
	if errors.As(err, &reported) {
		return true
	}
	var hcFault *hc.Error
	if errors.As(err, &hcFault) {
		return true
	}
	var herdrFault *hc.HerdrError
	return errors.As(err, &herdrFault)
}
