// Kleine Helfer des Ticks: Text-, Zahlen- und Zeitwerte aus Tickets.
package tick

import (
	"errors"
	"strconv"
	"strings"
	"unicode"

	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/wake"
)

// ticketText liest `ticket[key]` als Text; alles andere wird leer.
func ticketText(ticket *jsonv.Object, key string) string {
	value, _ := ticket.Get(key)
	text, _ := value.(string)
	return text
}

// objectValue liest ein Feld eines geordneten Objekts; fehlt es, kommt nil.
func objectValue(object *jsonv.Object, key string) any {
	if object == nil {
		return nil
	}
	value, _ := object.Get(key)
	return value
}

// objectText liest ein Textfeld; fehlt es, kommt der leere Text.
func objectText(object *jsonv.Object, key string) string {
	if object == nil {
		return ""
	}
	value, _ := object.Get(key)
	text, _ := value.(string)
	return text
}

// int64Of liest einen Zähler aus einem beliebigen Ticket-Wert, sonst 0.
func int64Of(value any) int64 {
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
func intValue(object *jsonv.Object, key string) int64 {
	if object == nil {
		return 0
	}
	value, _ := object.Get(key)
	return int64Of(value)
}

// toFloat liest eine Zahl aus Zahlen oder Text; sonst false.
func toFloat(value any) (float64, bool) {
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

// isTruthy bewertet einen Wert als wahr oder falsch.
func isTruthy(value any) bool {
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
	case jsonv.Array:
		return len(typed) > 0
	case []any:
		return len(typed) > 0
	case *jsonv.Object:
		return typed != nil && typed.Len() > 0
	}
	return true
}

// arrayOf liefert den Wert als Liste, sonst nil.
func arrayOf(value any) []any {
	switch typed := value.(type) {
	case jsonv.Array:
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

// stallOf liefert den Stillstand des Tickets, wenn er eine Regel nennt.
func stallOf(ticket *jsonv.Object) *jsonv.Object {
	value, _ := ticket.Get("stall")
	stall, ok := value.(*jsonv.Object)
	if !ok || !isTruthy(objectValue(stall, "rule")) {
		return nil
	}
	return stall
}

// stallText liest ein Textfeld des Stillstands.
func stallText(stall *jsonv.Object, key string) string {
	return objectText(stall, key)
}

// waiting liefert die Text-Einträge aus `waiting`.
func waiting(ticket *jsonv.Object) []string {
	value, _ := ticket.Get("waiting")
	out := []string{}
	for _, item := range arrayOf(value) {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// assignee liefert den Bearbeiter in Kleinbuchstaben ohne Leerraum.
func assignee(ticket *jsonv.Object) string {
	value, _ := ticket.Get("assignee")
	text, _ := value.(string)
	return strings.ToLower(strings.TrimSpace(text))
}

// liveSession meldet, ob eine Session des Tickets läuft.
func liveSession(ticket *jsonv.Object, live map[string]jsonv.Value) bool {
	value, _ := ticket.Get("sessions")
	for _, item := range arrayOf(value) {
		session, ok := item.(*jsonv.Object)
		if !ok {
			continue
		}
		if _, exists := live[objectText(session, "name")]; exists {
			return true
		}
	}
	return false
}

// workingSession meldet, ob eine laufende Session des Tickets arbeitet.
func workingSession(ticket *jsonv.Object, live map[string]jsonv.Value) bool {
	value, _ := ticket.Get("sessions")
	for _, item := range arrayOf(value) {
		session, ok := item.(*jsonv.Object)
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

// wakeBusy meldet, ob die Roster-Zeile beschäftigt ist.
func wakeBusy(row jsonv.Value) bool {
	return wake.Busy(row)
}

// lastActivity liefert den jüngsten Zeitstempel aus Aktualisierung,
// Kommentaren und gestarteten Sessions.
func lastActivity(ticket *jsonv.Object, live map[string]jsonv.Value) int64 {
	updated, _ := ticket.Get("updated_at")
	stamps := []int64{int64Of(updated)}
	comments, _ := ticket.Get("comments")
	for _, item := range arrayOf(comments) {
		comment, ok := item.(*jsonv.Object)
		if !ok {
			continue
		}
		at, _ := comment.Get("at")
		stamps = append(stamps, int64Of(at))
	}
	sessions, _ := ticket.Get("sessions")
	for _, item := range arrayOf(sessions) {
		session, ok := item.(*jsonv.Object)
		if !ok {
			continue
		}
		if _, exists := live[objectText(session, "name")]; !exists {
			continue
		}
		started, _ := session.Get("started_at")
		stamps = append(stamps, int64Of(started))
	}
	best := stamps[0]
	for _, stamp := range stamps[1:] {
		if stamp > best {
			best = stamp
		}
	}
	return best
}

// stamp liefert `updated_at`, sonst `created_at`.
func stamp(ticket *jsonv.Object) int64 {
	updated, _ := ticket.Get("updated_at")
	created, _ := ticket.Get("created_at")
	if value := int64Of(updated); value != 0 {
		return value
	}
	return int64Of(created)
}

// lastEntry beschreibt den letzten Kommentar als „Autor: Text“.
func lastEntry(ticket *jsonv.Object) string {
	comments, _ := ticket.Get("comments")
	list := arrayOf(comments)
	if len(list) == 0 {
		return "keine Kommentare"
	}
	last, ok := list[len(list)-1].(*jsonv.Object)
	if !ok {
		return "?: „“"
	}
	author := objectText(last, "author")
	if author == "" {
		author = "?"
	}
	return author + ": „" + snippet(objectText(last, "text")) + "“"
}

// snippet fasst Leerraum zusammen und kürzt auf 120 Zeichen.
func snippet(text string) string {
	joined := strings.Join(strings.FieldsFunc(text, isSpaceRune), " ")
	runes := []rune(joined)
	if len(runes) > 120 {
		return string(runes[:120])
	}
	return joined
}

// isSpaceRune erkennt die Leerraumzeichen, die snippet zusammenfasst.
func isSpaceRune(runeValue rune) bool {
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

// mins formatiert Millisekunden als Minuten.
func mins(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	return strconv.FormatInt(ms/minute, 10) + " Min."
}

// line baut die Ergebniszeile einer Regel.
func line(ticket *jsonv.Object, number int, rule, text, reason string) string {
	return ticketText(ticket, "id") + ": Regel " + strconv.Itoa(number) + " (" + rule +
		"): " + text + " – " + reason
}

// eventReason formatiert den Grund eines Regelereignisses.
func eventReason(number int, rule, reason string) string {
	return "Regel " + strconv.Itoa(number) + " (" + rule + "): " + reason
}

// displayValue zeigt einen leeren Wert als "None".
func displayValue(result string) string {
	if result == "" {
		return "None"
	}
	return result
}

// fault meldet die Fehler, die die CLI als Benutzer- oder Umgebungsfehler
// ausgibt.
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
