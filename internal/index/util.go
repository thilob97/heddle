// Package index baut die Lesemodelle: Ticket-Einträge, Textausgaben, Inbox,
// Kosten, Liegezeiten und Alarme.
package index

import (
	"math"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
)

// asObject liefert den Wert nur, wenn er ein JSON-Objekt ist.
func asObject(value any) *jsonv.Object {
	object, _ := value.(*jsonv.Object)
	return object
}

// asArray liefert den Wert nur, wenn er eine JSON-Liste ist.
// arrayType meldet, ob der Wert eine JSON-Liste ist – auch eine leere;
// asArray allein unterscheidet eine leere Liste nicht von nil.
func arrayType(value any) bool {
	switch value.(type) {
	case jsonv.Array, []any:
		return true
	}
	return false
}

func asArray(value any) []any {
	switch typed := value.(type) {
	case jsonv.Array:
		return []any(typed)
	case []any:
		return typed
	}
	return nil
}

// isTruthy bildet den Wahrheitswert für die hier vorkommenden Typen ab.
func isTruthy(value any) bool {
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
	case *jsonv.Object:
		return typed.Len() > 0
	case jsonv.Array:
		return len(typed) > 0
	case []any:
		return len(typed) > 0
	}
	return true
}

// formatText bildet Werte als Text ab, wie er in Ausgaben vorkommt.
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
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return jsonv.FormatFloat(typed)
	case *jsonv.Object:
		return formatObject(typed)
	case jsonv.Array:
		return formatArray(typed)
	case []any:
		return formatArray(typed)
	}
	return ""
}

func formatObject(object *jsonv.Object) string {
	parts := make([]string, 0, object.Len())
	for _, key := range object.Keys() {
		value, _ := object.Get(key)
		parts = append(parts, jsonv.Quote(key)+": "+formatValue(value))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func formatArray(array []any) string {
	parts := make([]string, 0, len(array))
	for _, value := range array {
		parts = append(parts, formatValue(value))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func formatValue(value any) string {
	switch typed := value.(type) {
	case string:
		return jsonv.Quote(typed)
	case nil:
		return "None"
	case *jsonv.Object:
		return formatObject(typed)
	case jsonv.Array:
		return formatArray(typed)
	case []any:
		return formatArray(typed)
	}
	return formatText(value)
}

// orDefault ersetzt leere Werte und nil durch den Vorgabetext; andere Werte
// werden als Text ausgegeben.
func orDefault(value any, fallback string) string {
	if !isTruthy(value) {
		return fallback
	}
	return formatText(value)
}

// joinText verbindet eine Liste mit ", ".
func joinText(value any) string {
	items := asArray(value)
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, formatText(item))
	}
	return strings.Join(parts, ", ")
}

// intOrZero liest eine Ganzzahl, sonst 0.
func intOrZero(value any) int64 {
	if !isTruthy(value) {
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

// floatOrZero liest eine Gleitkommazahl, sonst 0.
func floatOrZero(value any) float64 {
	if !isTruthy(value) {
		return 0
	}
	number, ok := toFloat(value)
	if !ok {
		return 0
	}
	return number
}

// round6 rundet dezimal auf sechs Stellen; halbe Werte gehen zur geraden
// Ziffer.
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

// textSlice kürzt Text auf höchstens `limit` Zeichen, nicht Bytes.
func textSlice(value any, limit int) string {
	object, ok := value.(string)
	if !ok {
		if !isTruthy(value) {
			return ""
		}
		object = formatText(value)
	}
	return truncate(object, limit)
}

// strOrEmpty liefert den Text eines Werts oder einen leeren Text.
func strOrEmpty(value any) string {
	if !isTruthy(value) {
		return ""
	}
	return formatText(value)
}
