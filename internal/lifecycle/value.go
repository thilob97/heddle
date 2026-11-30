// Kleine Umwandlungen für GitHub-Issue-Daten.
package lifecycle

import (
	"strconv"
	"strings"
)

// valueText gibt skalare Werte als Text zurück.
func valueText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	}
	return ""
}

// integerValue liest einen ganzzahligen Wert.
func integerValue(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		if float64(int64(typed)) == typed {
			return int64(typed), true
		}
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case string:
		number, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err == nil {
			return number, true
		}
	}
	return 0, false
}
