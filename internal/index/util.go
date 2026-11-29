// Package index baut die Lesemodelle nach, die fablib.index, fablib.render
// und fablib.costs liefern: Ticket-Einträge, Textausgaben, Inbox, Kosten,
// Liegezeiten und Alarme.
package index

import (
	"math"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/pyjson"
)

// asObject liefert den Wert nur, wenn er ein JSON-Objekt ist.
func asObject(value any) *pyjson.Object {
	object, _ := value.(*pyjson.Object)
	return object
}

// asArray liefert den Wert nur, wenn er eine JSON-Liste ist.
// arrayType meldet, ob der Wert eine JSON-Liste ist – auch eine leere.
// `asArray` allein unterscheidet [] nicht von nil, Python aber schon.
func arrayType(value any) bool {
	switch value.(type) {
	case pyjson.Array, []any:
		return true
	}
	return false
}

func asArray(value any) []any {
	switch typed := value.(type) {
	case pyjson.Array:
		return []any(typed)
	case []any:
		return typed
	}
	return nil
}

// truthy bildet Pythons Wahrheitswert für die hier vorkommenden Typen ab.
func truthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case float64:
		return typed != 0
	case *pyjson.Object:
		return typed.Len() > 0
	case pyjson.Array:
		return len(typed) > 0
	case []any:
		return len(typed) > 0
	}
	return true
}

// pyStr bildet str() für die Werte ab, die in Ausgaben vorkommen.
func pyStr(value any) string {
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
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return pyjson.Float(typed)
	case *pyjson.Object:
		return reprObject(typed)
	case pyjson.Array:
		return reprArray(typed)
	case []any:
		return reprArray(typed)
	}
	return ""
}

func reprObject(object *pyjson.Object) string {
	parts := make([]string, 0, object.Len())
	for _, key := range object.Keys() {
		value, _ := object.Get(key)
		parts = append(parts, pyjson.Repr(key)+": "+pyRepr(value))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func reprArray(array []any) string {
	parts := make([]string, 0, len(array))
	for _, value := range array {
		parts = append(parts, pyRepr(value))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func pyRepr(value any) string {
	switch typed := value.(type) {
	case string:
		return pyjson.Repr(typed)
	case nil:
		return "None"
	case *pyjson.Object:
		return reprObject(typed)
	case pyjson.Array:
		return reprArray(typed)
	case []any:
		return reprArray(typed)
	}
	return pyStr(value)
}

// orDefault entspricht `value or default` für Textfelder: leere Werte und
// None werden ersetzt, andere Werte als Text ausgegeben.
func orDefault(value any, fallback string) string {
	if !truthy(value) {
		return fallback
	}
	return pyStr(value)
}

// joinPy entspricht `", ".join(liste)`.
func joinPy(value any) string {
	items := asArray(value)
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, pyStr(item))
	}
	return strings.Join(parts, ", ")
}

// intOr0 entspricht `int(value or 0)`.
func intOr0(value any) int64 {
	if !truthy(value) {
		return 0
	}
	number, ok := toInt(value)
	if !ok {
		return 0
	}
	return number
}

func toInt(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case float64:
		return int64(typed), true
	case bool:
		if typed {
			return 1, true
		}
		return 0, true
	case string:
		trimmed := strings.TrimSpace(typed)
		number, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil {
			return 0, false
		}
		return number, true
	}
	return 0, false
}

func toFloat(value any) (float64, bool) {
	switch typed := value.(type) {
	case int:
		return float64(typed), true
	case int64:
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

// floatOr0 entspricht `float(value or 0)`.
func floatOr0(value any) float64 {
	if !truthy(value) {
		return 0
	}
	number, ok := toFloat(value)
	if !ok {
		return 0
	}
	return number
}

// round6 entspricht Pythons round(value, 6): dezimal gerundet, halbe Werte
// zur geraden Ziffer.
func round6(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return value
	}
	rounded, err := strconv.ParseFloat(strconv.FormatFloat(value, 'f', 6, 64), 64)
	if err != nil {
		return value
	}
	return rounded
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// pySlice entspricht `text[:limit]` in Python (Zeichen, nicht Bytes).
func pySlice(value any, limit int) string {
	object, ok := value.(string)
	if !ok {
		if !truthy(value) {
			return ""
		}
		object = pyStr(value)
	}
	return truncate(object, limit)
}

// strOrEmpty entspricht `str(value or "")`.
func strOrEmpty(value any) string {
	if !truthy(value) {
		return ""
	}
	return pyStr(value)
}
