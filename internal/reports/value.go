// Wert-Hilfen für die Auswertungen: Wahrheitswerte, Zahlen und das
// Runden auf n Stellen.
package reports

import (
	"math"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
)

// isTruthy bewertet einen gelesenen JSON-Wert als wahr oder falsch.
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
	case float64:
		return typed != 0
	case jsonv.Array:
		return len(typed) > 0
	case *jsonv.Object:
		return typed.Len() > 0
	}
	return true
}

// number liefert den Zahlenwert und meldet, ob der Wert eine Zahl war.
func number(value any) (float64, bool) {
	switch typed := value.(type) {
	case int64:
		return float64(typed), true
	case float64:
		return typed, true
	}
	return 0, false
}

// roundPy rundet dezimal auf die angegebenen Stellen; halbe Werte gehen
// zur geraden Ziffer.
func roundPy(value float64, digits int) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return value
	}
	rounded, err := strconv.ParseFloat(strconv.FormatFloat(value, 'f', digits, 64), 64)
	if err != nil {
		return value
	}
	return rounded
}

// field liest ein Feld eines Objekts; fehlt es, ist es nil.
func field(object *jsonv.Object, key string) any {
	if object == nil {
		return nil
	}
	value, _ := object.Get(key)
	return value
}

// fieldText liefert den Text eines Feldes; ohne Textform kommt "".
func fieldText(value any) string {
	text, err := objValueErr(value)
	if err != nil {
		return ""
	}
	return text
}

// objValueErr liefert den Text eines Werts; Objekte und Listen haben keine
// Textform.
func objValueErr(value any) (string, error) {
	switch typed := value.(type) {
	case nil:
		return "None", nil
	case string:
		return typed, nil
	case bool:
		if typed {
			return "True", nil
		}
		return "False", nil
	case int64:
		return formatInt(typed), nil
	case float64:
		return jsonv.FormatFloat(typed), nil
	}
	return "", errNoText
}

// intField entspricht `row[key]` für ganze Zahlen.
func intField(object *jsonv.Object, key string) int64 {
	value := field(object, key)
	number, _ := value.(int64)
	return number
}

// parseFloat liest eine Gleitkommazahl aus Text.
func parseFloat(text string) (float64, bool) {
	value, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

// parseInt liest eine ganze Zahl aus Text.
func parseInt(text string) (int64, bool) {
	value, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

// formatInt schreibt eine ganze Zahl als Text.
func formatInt(value int64) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	digits := ""
	for value != 0 {
		digit := value % 10
		if digit < 0 {
			digit = -digit
		}
		digits = string(rune('0'+digit)) + digits
		value /= 10
	}
	if negative {
		return "-" + digits
	}
	return digits
}

type noTextError struct{}

func (noTextError) Error() string { return "kein Text" }

var errNoText = noTextError{}
