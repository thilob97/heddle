// Beendete Agenten-Sessions erkennen und je Session genau einmal melden.
// Gelesen wird `hc ls --all --json` plus `hc get` und `hc read`; ein Vermerk am
// Session-Eintrag macht die Meldung idempotent.
package sessions

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/hc"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

const (
	// lastLines und lastChars begrenzen den mitgeschriebenen Bildschirmtext.
	lastLines = 20
	lastChars = 2000
)

// openStatuses sind die Status, in denen eine Session noch zählt.
var openStatuses = []string{"todo", "doing"}

// Item ist eine beendete Session samt Meldung.
type Item struct {
	Session *jsonv.Object
	Summary string
	Line    string
}

// Event ist ein noch nicht geschriebenes `session_ended`-Ereignis. Es wird
// gesammelt, damit ein CAS-Konflikt es verwirft.
type Event struct {
	Kind   string
	Ticket string
	Actor  string
	Target string
	Text   string
	Reason string
}

// Report meldet beendete Sessions: Ende je Ticket und geänderte Ticket-IDs.
// `lines` nimmt lesbare Zeilen auf; im Trockenlauf wird nichts geschrieben.
func Report(db *store.DB, tx *store.Tx, tickets []*jsonv.Object, live map[string]jsonv.Value,
	lines *[]string, dry bool) (map[string][]Item, map[string]bool, error) {
	ended, changed, events, err := Collect(tickets, live, lines, dry)
	if err != nil {
		return nil, nil, err
	}
	if !dry {
		for _, event := range events {
			if err := db.AppendEvent(tx, event.Kind, event.Ticket, event.Actor,
				event.Target, event.Text, event.Reason); err != nil {
				return nil, nil, err
			}
		}
	}
	return ended, changed, nil
}

// Collect liefert die Meldungen ohne Schreibzugriff: Ereignisse kommen zurück,
// das Ticket wird nur im Speicher geändert. So kann der Aufrufer erst extern
// arbeiten (hc) und dann zusammen mit dem Ticket committen.
func Collect(tickets []*jsonv.Object, live map[string]jsonv.Value,
	lines *[]string, dry bool) (map[string][]Item, map[string]bool, []Event, error) {
	if lines == nil {
		lines = &[]string{}
	}
	events := []Event{}
	rows, err := hc.Ls(true)
	if err != nil {
		return map[string][]Item{}, map[string]bool{}, events, nil
	}
	byAddress, byName := indexRows(rows)
	ended := map[string][]Item{}
	changed := map[string]bool{}
	for _, ticket := range tickets {
		status, _ := ticket.Get("status")
		text, _ := status.(string)
		if !contains(openStatuses, text) {
			continue
		}
		found, dirty, err := ticketSessions(ticket, live, byAddress, byName, lines, dry, &events)
		if err != nil {
			return nil, nil, nil, err
		}
		id, err := ticketID(ticket)
		if err != nil {
			return nil, nil, nil, err
		}
		if len(found) > 0 {
			ended[id] = found
		}
		if dirty {
			changed[id] = true
		}
	}
	return ended, changed, events, nil
}

// indexRows indiziert Terminalzeilen nach Adresse und Name.
func indexRows(rows []jsonv.Value) (map[string]jsonv.Value, map[string][]jsonv.Value) {
	byAddress := map[string]jsonv.Value{}
	byName := map[string][]jsonv.Value{}
	for _, row := range rows {
		if !row.IsObject() {
			continue
		}
		if address := row.Obj.GetOr("address"); address.IsTruthy() {
			if address.Kind == jsonv.StringKind {
				byAddress[address.Text] = row
			}
		}
		if name := row.Obj.GetOr("name"); name.IsTruthy() {
			if name.Kind == jsonv.StringKind {
				byName[name.Text] = append(byName[name.Text], row)
			}
		}
	}
	return byAddress, byName
}

// ticketSessions prüft die Sessions eines Tickets; dirty meldet Änderungen.
func ticketSessions(ticket *jsonv.Object, live map[string]jsonv.Value,
	byAddress map[string]jsonv.Value, byName map[string][]jsonv.Value,
	lines *[]string, dry bool, events *[]Event) ([]Item, bool, error) {
	found := []Item{}
	dirty := false
	id, err := ticketID(ticket)
	if err != nil {
		return nil, false, err
	}
	raw, _ := ticket.Get("sessions")
	for _, value := range arrayOf(raw) {
		session, ok := value.(*jsonv.Object)
		if !ok {
			continue
		}
		nameValue, _ := session.Get("name")
		name, _ := nameValue.(string)
		if name == "" {
			continue
		}
		if _, seen := live[name]; seen {
			if !alreadyTrue(session, "seen_live") {
				if !dry {
					session.Set("seen_live", true)
					dirty = true
				}
			}
			continue
		}
		if ended, ok := session.Get("ended"); ok {
			if _, isObject := ended.(*jsonv.Object); isObject {
				continue
			}
		}
		row, hasRow := rowOf(session, byAddress, byName)
		var item *Item
		if hasRow {
			if state := row.Obj.GetOr("state"); state.Kind != jsonv.StringKind || state.Text != "finished" {
				continue
			}
			item, err = finished(ticket, id, session, name, row, lines, dry, events)
		} else if !alreadyTrue(session, "seen_live") {
			item, err = missing(id, session, name, lines, dry, events)
		} else {
			item, err = vanished(id, session, name, lines, dry, events)
		}
		if err != nil {
			return nil, false, err
		}
		if item != nil {
			found = append(found, *item)
			dirty = true
		}
	}
	return found, dirty, nil
}

// alreadyTrue meldet, ob das Feld der Session wahr ist.
func alreadyTrue(session *jsonv.Object, key string) bool {
	value, ok := session.Get(key)
	return ok && isTruthy(value)
}

// rowOf findet die Terminalzeile einer Session über Adresse oder Namen.
func rowOf(session *jsonv.Object, byAddress map[string]jsonv.Value,
	byName map[string][]jsonv.Value) (jsonv.Value, bool) {
	terminalValue, _ := session.Get("terminal")
	if terminal, ok := terminalValue.(string); ok && terminal != "" {
		if row, found := byAddress[terminal]; found {
			return row, true
		}
	}
	nameValue, _ := session.Get("name")
	name, _ := nameValue.(string)
	rows := byName[name]
	if len(rows) == 0 {
		return jsonv.Nil(), false
	}
	return rows[len(rows)-1], true
}

// finished verarbeitet eine beendete Session und schreibt die Meldung.
func finished(ticket *jsonv.Object, id string, session *jsonv.Object,
	name string, row jsonv.Value, lines *[]string, dry bool, events *[]Event) (*Item, error) {
	address := row.Obj.GetOr("address")
	terminal := ""
	if address.Kind == jsonv.StringKind {
		terminal = address.Text
	} else if value, ok := session.Get("terminal"); ok {
		terminal, _ = value.(string)
	}
	detail := jsonv.Nil()
	tail := ""
	if !dry {
		if fetched, err := hc.Get(terminal); err == nil {
			detail = fetched
		}
		tail = hc.Read(terminal)
	}
	code := jsonv.Nil()
	codeSet := false
	if detail.IsObject() {
		if value, ok := detail.Obj.Get("exit_code"); ok {
			code, codeSet = value, true
		}
	}
	if !codeSet {
		if value, ok := row.Obj.Get("exit_code"); ok {
			code = value
		}
	}
	finishedValue := jsonv.Nil()
	if detail.IsObject() {
		if value, ok := detail.Obj.Get("finished_ms"); ok {
			finishedValue = value
		}
	}
	reason := ""
	if detail.IsObject() {
		if value, ok := detail.Obj.Get("reason"); ok && value.IsTruthy() {
			reason = valueText(value)
		}
	}
	if reason == "" {
		if value, ok := row.Obj.Get("reason"); ok && value.IsTruthy() {
			reason = valueText(value)
		}
	}
	reason = strings.TrimFunc(reason, isSpaceRune)
	summary := summaryText(code, finishedValue, reason)
	if dry {
		*lines = append(*lines, id+": geplant: session_ended für "+name+" – "+summary)
		return &Item{Session: session, Summary: summary}, nil
	}
	text := Clip(tail)
	*events = append(*events, Event{Kind: "session_ended", Ticket: id, Actor: "heddle",
		Target: name, Text: text, Reason: summary})
	at := finishedValue
	if !at.IsTruthy() {
		now, err := clock.NowMS()
		if err != nil {
			return nil, err
		}
		at = jsonv.Value{Kind: jsonv.NumberKind, Text: strconv.FormatInt(now, 10)}
	}
	session.Set("ended", jsonv.New().
		Set("at", valueAny(at)).
		Set("code", valueAny(code)).
		Set("reason", reason).
		Set("terminal", nullableText(terminal)))
	line := id + ": Session " + name + " beendet – " + summary
	*lines = append(*lines, line)
	return &Item{Session: session, Summary: summary, Line: line}, nil
}

// missing meldet eine Session, die nie sichtbar war.
func missing(id string, session *jsonv.Object,
	name string, lines *[]string, dry bool, events *[]Event) (*Item, error) {
	summary := "Fehlstart: Session nie sichtbar"
	return markEnded(id, session, name, summary, lines, dry, true, events)
}

// vanished meldet eine Session, die ohne Abschlusszeile verschwand.
func vanished(id string, session *jsonv.Object,
	name string, lines *[]string, dry bool, events *[]Event) (*Item, error) {
	summary := "Verschwunden ohne Abschlusszeile"
	return markEnded(id, session, name, summary, lines, dry, false, events)
}

// markEnded schreibt das session_ended-Ereignis und den Vermerk.
func markEnded(id string, session *jsonv.Object, name, summary string,
	lines *[]string, dry, missing bool, events *[]Event) (*Item, error) {
	if dry {
		*lines = append(*lines, id+": geplant: session_ended für "+name+" – "+summary)
		return &Item{Session: session, Summary: summary}, nil
	}
	*events = append(*events, Event{Kind: "session_ended", Ticket: id, Actor: "heddle",
		Target: name, Reason: summary})
	now, err := clock.NowMS()
	if err != nil {
		return nil, err
	}
	terminalValue, _ := session.Get("terminal")
	session.Set("ended", jsonv.New().
		Set("at", now).
		Set("code", nil).
		Set("reason", summary).
		Set("terminal", terminalValue))
	line := id + ": Session " + name + " – " + summary
	if !missing {
		line = id + ": Session " + name + " beendet – " + summary
	}
	*lines = append(*lines, line)
	return &Item{Session: session, Summary: summary, Line: line}, nil
}

// Ended liefert die zuletzt beendete Session als Meldung.
func Ended(ticket *jsonv.Object) ([]Item, error) {
	var best *jsonv.Object
	bestAt := int64(0)
	found := false
	raw, _ := ticket.Get("sessions")
	for _, value := range arrayOf(raw) {
		session, ok := value.(*jsonv.Object)
		if !ok {
			continue
		}
		markerValue, ok := session.Get("ended")
		if !ok {
			continue
		}
		marker, ok := markerValue.(*jsonv.Object)
		if !ok {
			continue
		}
		atValue, _ := marker.Get("at")
		at, err := intOrZero(atValue)
		if err != nil {
			return nil, err
		}
		if !found || at >= bestAt {
			bestAt = at
			best = session
			found = true
		}
	}
	if best == nil {
		return nil, nil
	}
	markerValue, _ := best.Get("ended")
	marker, _ := markerValue.(*jsonv.Object)
	codeValue, _ := marker.Get("code")
	reasonValue, _ := marker.Get("reason")
	reason := ""
	if text, ok := reasonValue.(string); ok {
		reason = strings.TrimFunc(text, isSpaceRune)
	}
	summary := summaryText(jsonvValue(codeValue), jsonvValue(bestAt), reason)
	return []Item{{Session: best, Summary: summary}}, nil
}

// summaryText baut die Zusammenfassung aus Exit, Ende und Grund.
func summaryText(code, finished jsonv.Value, reason string) string {
	parts := []string{"Exit unbekannt"}
	if code.Kind != jsonv.NullKind {
		parts = []string{"Exit " + valueText(code)}
	}
	if finished.IsTruthy() {
		if number, err := intOrZeroValue(finished); err == nil && number != 0 {
			parts = append(parts, "Ende "+when(number))
		}
	}
	if reason != "" {
		parts = append(parts, "Grund "+reason)
	}
	return strings.Join(parts, " · ")
}

// when formatiert einen Zeitpunkt für Meldungen.
func when(ms int64) string {
	return time.UnixMilli(ms).Local().Format("2006-01-02 15:04")
}

// Clip liefert die letzten Zeilen; der Hinweis nennt die tatsächlich gekürzte
// Quelle.
func Clip(text string) string {
	lines := []string{}
	for _, line := range splitLines(text) {
		lines = append(lines, strings.TrimRightFunc(line, isSpaceRune))
	}
	for len(lines) > 0 && strings.TrimFunc(lines[0], isSpaceRune) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimFunc(lines[len(lines)-1], isSpaceRune) == "" {
		lines = lines[:len(lines)-1]
	}
	cutLines := len(lines) > lastLines
	cutChars := false
	if cutLines {
		lines = lines[len(lines)-lastLines:]
	}
	out := strings.Join(lines, "\n")
	if utf8.RuneCountInString(out) > lastChars {
		out = lastRunes(out, lastChars)
		cutChars = true
	}
	if cutLines || cutChars {
		parts := []string{}
		if cutLines {
			parts = append(parts, "letzte 20 Zeilen")
		}
		if cutChars {
			parts = append(parts, "letzte 2000 Zeichen")
		}
		note := "[… gekürzt: hc read, " + strings.Join(parts, " und ") + "]"
		if out != "" {
			out += "\n" + note
		} else {
			out = note
		}
	}
	return out
}

// lastRunes liefert die letzten `limit` Zeichen.
func lastRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[len(runes)-limit:])
}

// ticketID liest die Ticket-ID.
func ticketID(ticket *jsonv.Object) (string, error) {
	value, _ := ticket.Get("id")
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("Ticket hat keine gültige ID (%T)", value)
	}
	return text, nil
}

// nullableText liefert nil für leeren Text, sonst den Text.
func nullableText(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// valueAny wandelt einen Wert aus dem geordneten Modell in das `any`-Modell.
func valueAny(value jsonv.Value) any {
	switch value.Kind {
	case jsonv.StringKind:
		return value.Text
	case jsonv.NumberKind:
		if number, err := strconv.ParseInt(value.Text, 10, 64); err == nil {
			return number
		}
		return value.Text
	case jsonv.BoolKind:
		return value.Flag
	case jsonv.ArrayKind:
		out := make([]any, 0, len(value.Items))
		for _, item := range value.Items {
			out = append(out, valueAny(item))
		}
		return out
	case jsonv.ObjectKind:
		out := jsonv.New()
		for _, key := range value.Obj.Keys() {
			item, _ := value.Obj.Get(key)
			out.Set(key, valueAny(item))
		}
		return out
	}
	return nil
}

// jsonvValue wandelt einen Wert aus dem `any`-Modell in das geordnete Modell.
func jsonvValue(value any) jsonv.Value {
	switch typed := value.(type) {
	case nil:
		return jsonv.Nil()
	case string:
		return jsonv.String(typed)
	case bool:
		return jsonv.Boolean(typed)
	case int64:
		return jsonv.Value{Kind: jsonv.NumberKind, Text: strconv.FormatInt(typed, 10)}
	case int:
		return jsonv.Value{Kind: jsonv.NumberKind, Text: strconv.Itoa(typed)}
	case float64:
		return jsonv.Value{Kind: jsonv.NumberKind, Text: jsonv.FormatFloat(typed)}
	case *jsonv.Object:
		return jsonv.ObjectValue(toValueObject(typed))
	}
	return jsonv.Nil()
}

// toValueObject wandelt ein `any`-Objekt in das geordnete Modell.
func toValueObject(object *jsonv.Object) *jsonv.ValueObject {
	out := jsonv.NewValueObject()
	for _, key := range object.Keys() {
		value, _ := object.Get(key)
		out.Set(key, jsonvValue(value))
	}
	return out
}

// formatText liefert die Textform eines Werts für Meldungen.
func formatText(value any) string {
	switch typed := value.(type) {
	case nil:
		return "None"
	case string:
		return typed
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case int64:
		return strconv.FormatInt(typed, 10)
	case int:
		return strconv.Itoa(typed)
	case float64:
		return jsonv.FormatFloat(typed)
	}
	return ""
}

// valueText liefert die Textform eines geordneten Werts für Meldungen.
func valueText(value jsonv.Value) string {
	switch value.Kind {
	case jsonv.StringKind:
		return value.Text
	case jsonv.NumberKind:
		return value.Text
	case jsonv.BoolKind:
		if value.Flag {
			return "True"
		}
		return "False"
	}
	return "None"
}

// intOrZero liest eine Zahl; fehlende Werte ergeben 0.
func intOrZero(value any) (int64, error) {
	switch typed := value.(type) {
	case nil:
		return 0, nil
	case int64:
		return typed, nil
	case int:
		return int64(typed), nil
	case float64:
		return int64(typed), nil
	}
	return 0, fmt.Errorf("Ticket-Feld ist keine Zahl (%T)", value)
}

// intOrZeroValue liest eine Zahl aus dem geordneten Modell.
func intOrZeroValue(value jsonv.Value) (int64, error) {
	if value.Kind != jsonv.NumberKind {
		return 0, nil
	}
	return strconv.ParseInt(value.Text, 10, 64)
}

// arrayOf liefert den Wert als Liste oder nil.
func arrayOf(value any) []any {
	if items, ok := value.(jsonv.Array); ok {
		return items
	}
	if items, ok := value.([]any); ok {
		return items
	}
	return nil
}

// isTruthy meldet, ob ein Wert als wahr gilt: nil, false, 0, leere Texte und
// leere Listen oder Objekte sind falsch, alles andere ist wahr.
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

// contains meldet, ob eine Zeichenkette in der Liste steht.
func contains(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

// isSpaceRune meldet, ob ein Zeichen als Leerraum gilt.
func isSpaceRune(runeValue rune) bool {
	switch runeValue {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x1c, 0x1d, 0x1e, 0x1f, 0x85, 0xa0:
		return true
	}
	return runeValue > 0x7f && unicode.IsSpace(runeValue)
}

// splitLines zerlegt Text an den üblichen Zeilengrenzen.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := []string{}
	current := strings.Builder{}
	runes := []rune(text)
	for index := 0; index < len(runes); index++ {
		runeValue := runes[index]
		if runeValue == '\r' {
			if index+1 < len(runes) && runes[index+1] == '\n' {
				index++
			}
			lines = append(lines, current.String())
			current.Reset()
			continue
		}
		if runeValue == '\n' || runeValue == '\v' || runeValue == '\f' ||
			runeValue == 0x1c || runeValue == 0x1d || runeValue == 0x1e ||
			runeValue == 0x85 || runeValue == 0x2028 || runeValue == 0x2029 {
			lines = append(lines, current.String())
			current.Reset()
			continue
		}
		current.WriteRune(runeValue)
	}
	if current.Len() > 0 {
		lines = append(lines, current.String())
	}
	return lines
}
