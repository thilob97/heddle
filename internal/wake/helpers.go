// Kleine Text- und Werthelfer für wake, sessions und die Orchestrator-Regeln:
// Wahrheitswert, Text, Listen und Erwähnungen.
package wake

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/jsonv"
)

// isSpaceRune meldet, ob ein Zeichen als Leerraum gilt.
func isSpaceRune(runeValue rune) bool {
	switch runeValue {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x1c, 0x1d, 0x1e, 0x1f, 0x85, 0xa0:
		return true
	}
	return runeValue > 0x7f && unicode.IsSpace(runeValue)
}

// trimText entfernt führenden und nachfolgenden Leerraum.
func trimText(text string) string {
	return strings.TrimFunc(text, isSpaceRune)
}

// trimRightText entfernt nachfolgenden Leerraum.
func trimRightText(text string) string {
	return strings.TrimRightFunc(text, isSpaceRune)
}

// collapseSpaces fasst Leerraumfolgen zu je einem Leerzeichen zusammen.
func collapseSpaces(text string) string {
	fields := strings.FieldsFunc(text, isSpaceRune)
	return strings.Join(fields, " ")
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

// objectOf liefert einen Wert als Objekt oder nil.
func objectOf(value any) *jsonv.Object {
	object, _ := value.(*jsonv.Object)
	return object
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

// arrayOfField liest ein Listenfeld eines Tickets und liefert seine Objekte.
func arrayOfField(ticket *jsonv.Object, key string) []*jsonv.Object {
	raw, _ := ticket.Get(key)
	out := []*jsonv.Object{}
	for _, item := range arrayOf(raw) {
		if object := objectOf(item); object != nil {
			out = append(out, object)
		}
	}
	return out
}

// stringOf wandelt einen Wert in Text; leere Werte ergeben "".
func stringOf(value any) (string, error) {
	if !isTruthy(value) {
		return "", nil
	}
	switch typed := value.(type) {
	case string:
		return typed, nil
	case bool:
		if typed {
			return "True", nil
		}
		return "False", nil
	case int64:
		return fmt.Sprintf("%d", typed), nil
	case int:
		return fmt.Sprintf("%d", typed), nil
	case float64:
		return jsonv.FormatFloat(typed), nil
	}
	return "", fmt.Errorf("str")
}

// intOrZero liest einen Zähler; fehlende Werte ergeben 0.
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
	return 0, fmt.Errorf("int")
}

// withoutKeys kopiert ein Objekt ohne die genannten Schlüssel und behält die
// Reihenfolge der übrigen.
func withoutKeys(object *jsonv.Object, keys ...string) *jsonv.Object {
	removed := map[string]bool{}
	for _, key := range keys {
		removed[key] = true
	}
	fresh := jsonv.New()
	for _, key := range object.Keys() {
		if removed[key] {
			continue
		}
		value, _ := object.Get(key)
		fresh.Set(key, value)
	}
	return fresh
}

// deleteKey entfernt einen Schlüssel und behält die Reihenfolge der übrigen.
func deleteKey(object *jsonv.Object, key string) *jsonv.Object {
	return withoutKeys(object, key)
}

// mentionPrefix meldet die Zeichen, die vor einem `@` eine Erwähnung
// ausschließen (E-Mail-Adressen).
func mentionPrefix(runeValue rune) bool {
	if runeValue >= 'a' && runeValue <= 'z' || runeValue >= 'A' && runeValue <= 'Z' ||
		runeValue >= '0' && runeValue <= '9' {
		return true
	}
	switch runeValue {
	case '.', '_', '%', '+', '-':
		return true
	}
	return false
}

// nameStart meldet ein zulässiges erstes Zeichen eines Namens.
func nameStart(runeValue rune) bool {
	return runeValue >= 'a' && runeValue <= 'z' || runeValue >= 'A' && runeValue <= 'Z'
}

// namePart meldet ein zulässiges weiteres Zeichen eines Namens.
func namePart(runeValue rune) bool {
	return nameStart(runeValue) || runeValue >= '0' && runeValue <= '9' ||
		runeValue == '_' || runeValue == '-'
}

// Mentions liefert jeden bekannten Namen höchstens einmal, in der Reihenfolge
// des Textes.
func Mentions(text string, known map[string]bool) []string {
	found := []string{}
	runes := []rune(text)
	for index := 0; index < len(runes); index++ {
		if runes[index] != '@' {
			continue
		}
		if index > 0 && mentionPrefix(runes[index-1]) {
			continue
		}
		start := index + 1
		if start >= len(runes) || !nameStart(runes[start]) {
			continue
		}
		end := start + 1
		for end < len(runes) && namePart(runes[end]) {
			end++
		}
		name := strings.ToLower(string(runes[start:end]))
		if known != nil && !known[name] {
			continue
		}
		if !containsName(found, name) {
			found = append(found, name)
		}
		index = end - 1
	}
	return found
}

// containsName meldet, ob eine Zeichenkette schon in der Liste steht.
func containsName(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

// prefixRunes liefert die ersten `limit` Zeichen.
func prefixRunes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// suffixRunes liefert die letzten `limit` Zeichen.
func suffixRunes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[len(runes)-limit:])
}

// formatCompactFloat formatiert eine Wartezeit kompakt für den Kommentar.
func formatCompactFloat(value float64) string {
	if math.IsNaN(value) {
		return "nan"
	}
	if math.IsInf(value, 1) {
		return "inf"
	}
	if math.IsInf(value, -1) {
		return "-inf"
	}
	return strconv.FormatFloat(value, 'g', 6, 64)
}

// nowMS liefert die aktuelle Zeit in Millisekunden und beachtet HEDDLE_NOW.
func nowMS() (int64, error) {
	return clock.NowMS()
}

// Trim entfernt führenden und nachfolgenden Leerraum.
func Trim(text string) string { return trimText(text) }
