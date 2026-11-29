// Kleine Python-Grundlagen, die wake, sessions und die Orchestrator-Regeln
// brauchen: Wahrheitswert, Text, Listen und Erwähnungen.
package wake

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/pyjson"
)

// pythonSpace ist str.isspace aus Python.
func pythonSpace(runeValue rune) bool {
	switch runeValue {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x1c, 0x1d, 0x1e, 0x1f, 0x85, 0xa0:
		return true
	}
	return runeValue > 0x7f && unicode.IsSpace(runeValue)
}

// pyStrip entspricht str.strip().
func pyStrip(text string) string {
	return strings.TrimFunc(text, pythonSpace)
}

// pyRStrip entspricht str.rstrip().
func pyRStrip(text string) string {
	return strings.TrimRightFunc(text, pythonSpace)
}

// pySplit entspricht `" ".join(text.split())`.
func pySplit(text string) string {
	fields := strings.FieldsFunc(text, pythonSpace)
	return strings.Join(fields, " ")
}

// truthy entspricht Pythons Wahrheitswert.
func truthy(value any) bool {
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

// objectOf liefert einen Wert als Objekt oder nil.
func objectOf(value any) *pyjson.Object {
	object, _ := value.(*pyjson.Object)
	return object
}

// arrayOf entspricht `value or []` für Listen.
func arrayOf(value any) []any {
	if items, ok := value.(pyjson.Array); ok {
		return items
	}
	if items, ok := value.([]any); ok {
		return items
	}
	return nil
}

// arrayOfField liest ein Listenfeld eines Tickets und liefert seine Objekte.
func arrayOfField(ticket *pyjson.Object, key string) []*pyjson.Object {
	raw, _ := ticket.Get(key)
	out := []*pyjson.Object{}
	for _, item := range arrayOf(raw) {
		if object := objectOf(item); object != nil {
			out = append(out, object)
		}
	}
	return out
}

// stringOf entspricht `str(value or "")`.
func stringOf(value any) (string, error) {
	if !truthy(value) {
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
		return pyjson.Float(typed), nil
	}
	return "", fmt.Errorf("str")
}

// intOrZero entspricht `int(value or 0)` für Zähler.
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

// withoutKeys entspricht `{k: v for k, v in obj.items() if k not in keys}`.
func withoutKeys(object *pyjson.Object, keys ...string) *pyjson.Object {
	removed := map[string]bool{}
	for _, key := range keys {
		removed[key] = true
	}
	fresh := pyjson.New()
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
func deleteKey(object *pyjson.Object, key string) *pyjson.Object {
	return withoutKeys(object, key)
}

// hasRunePrefix entspricht dem Lookbehind von MENTION_RE: kein `@` direkt
// hinter einem E-Mail-Zeichen.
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

// nameStart ist `[a-z]` unter re.IGNORECASE.
func nameStart(runeValue rune) bool {
	return runeValue >= 'a' && runeValue <= 'z' || runeValue >= 'A' && runeValue <= 'Z'
}

// namePart ist `[a-z0-9_-]` unter re.IGNORECASE.
func namePart(runeValue rune) bool {
	return nameStart(runeValue) || runeValue >= '0' && runeValue <= '9' ||
		runeValue == '_' || runeValue == '-'
}

// Mentions entspricht wake.mentions: jeder bekannte Name höchstens einmal, in
// der Reihenfolge des Textes.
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

// prefixRunes entspricht text[:limit] in Zeichen.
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

// suffixRunes entspricht text[-limit:] in Zeichen.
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

// pyG entspricht `f"{value:g}"` für die Wartezeit im Kommentar.
func pyG(value float64) string {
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

// nowMS entspricht store.now_ms und beachtet HEDDLE_NOW.
func nowMS() (int64, error) {
	return clock.NowMS()
}

// Trim entspricht str.strip().
func Trim(text string) string { return pyStrip(text) }
