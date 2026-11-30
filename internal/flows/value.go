// Werte, Platzhalter und Bedingungen der Workflow-Engine. Ausgaben sind
// Zeichenketten; Zahlen werden numerisch verglichen, und eine Bedingung ist
// ein einfacher Vergleich, niemals `eval`.
package flows

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
)

var (
	placeholderRE = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_-]+)\.([A-Za-z0-9_]+)\s*\}\}`)
	compareRE     = regexp.MustCompile(`(?s)^(.*?)\s*(==|!=|>=|<=|>|<|contains)\s*(.*)$`)
)

// Error ist eine ungültige Definition oder ein unbekannter Lauf; die CLI
// zeigt ihn wie `heddle` als „Fehler: …“.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func failf(format string, args ...any) error {
	return &Error{Msg: fmt.Sprintf(format, args...)}
}

// objectOf liefert einen Wert als Objekt oder nil.
func objectOf(value any) *jsonv.Object {
	object, _ := value.(*jsonv.Object)
	return object
}

// arrayOf liefert den Wert als Liste oder nil.
func arrayOf(value any) []any {
	switch typed := value.(type) {
	case jsonv.Array:
		return typed
	case []any:
		return typed
	}
	return nil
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

// cloneObject entspricht `dict(value)` und behält die Schlüsselreihenfolge.
func cloneObject(object *jsonv.Object) *jsonv.Object {
	result := jsonv.New()
	if object == nil {
		return result
	}
	for _, key := range object.Keys() {
		value, _ := object.Get(key)
		result.Set(key, value)
	}
	return result
}

// formatText liefert den Text der vorkommenden Werttypen.
func formatText(value any) string {
	switch typed := value.(type) {
	case nil:
		return "None"
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case string:
		return typed
	case int64:
		return strconv.FormatInt(typed, 10)
	case int:
		return strconv.Itoa(typed)
	case float64:
		return jsonv.FormatFloat(typed)
	case jsonv.Array:
		return formatValue(typed)
	case []any:
		return formatValue(typed)
	case *jsonv.Object:
		return formatValue(typed)
	}
	return fmt.Sprint(value)
}

// formatValue gibt Listen und Objekte als Text aus, wie ihn Fehlermeldungen
// brauchen.
func formatValue(value any) string {
	switch typed := value.(type) {
	case string:
		return jsonv.Quote(typed)
	case jsonv.Array:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, formatValue(item))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, formatValue(item))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case *jsonv.Object:
		if typed == nil {
			return "None"
		}
		parts := make([]string, 0, typed.Len())
		for _, key := range typed.Keys() {
			item, _ := typed.Get(key)
			parts = append(parts, jsonv.Quote(key)+": "+formatValue(item))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return formatText(value)
}

// textOr liefert den Text oder einen leeren Text.
func textOr(value any) string {
	if !isTruthy(value) {
		return ""
	}
	return formatText(value)
}

// intValue liest eine Zahl; das zweite Ergebnis meldet, ob der Wert
// umwandelbar war.
func intValue(value any) (int64, bool) {
	switch typed := value.(type) {
	case bool:
		if typed {
			return 1, true
		}
		return 0, true
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return 0, false
		}
		return int64(typed), true
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		if number, err := strconv.ParseInt(strings.ReplaceAll(text, "_", ""), 10, 64); err == nil {
			return number, true
		}
		if number, err := strconv.ParseFloat(strings.ReplaceAll(text, "_", ""), 64); err == nil {
			if math.IsNaN(number) || math.IsInf(number, 0) {
				return 0, false
			}
			return int64(number), true
		}
		return 0, false
	}
	return 0, false
}

// floatValue entspricht float(value) für Zahlen und Zahltexte.
func floatValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case bool:
		if typed {
			return 1, true
		}
		return 0, true
	case int64:
		return float64(typed), true
	case int:
		return float64(typed), true
	case float64:
		return typed, true
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		cleaned := strings.ReplaceAll(text, "_", "")
		lowered := strings.ToLower(cleaned)
		switch lowered {
		case "inf", "+inf", "infinity", "+infinity":
			return math.Inf(1), true
		case "-inf", "-infinity":
			return math.Inf(-1), true
		case "nan", "+nan", "-nan":
			return math.NaN(), true
		}
		number, err := strconv.ParseFloat(cleaned, 64)
		if err != nil {
			return 0, false
		}
		return number, true
	}
	return 0, false
}

// numberOrNone liefert den Zahlenwert oder meldet false.
func numberOrNone(value any) (float64, bool) {
	switch typed := value.(type) {
	case bool:
		return 0, false
	case int64:
		return float64(typed), true
	case int:
		return float64(typed), true
	case float64:
		return typed, true
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		return floatValue(text)
	}
	return 0, false
}

// resolve ersetzt Platzhalter `{{knoten.feld}}`; mit quote wird der Wert zu
// einem sicheren Shell-Argument.
func resolve(text string, outputs *jsonv.Object, quote bool) string {
	return placeholderRE.ReplaceAllStringFunc(text, func(match string) string {
		groups := placeholderRE.FindStringSubmatch(match)
		node := groups[1]
		field := groups[2]
		values, _ := outputs.Get(node)
		object := objectOf(values)
		if object == nil {
			return match
		}
		value, ok := object.Get(field)
		if !ok {
			return match
		}
		textValue := formatText(value)
		if boolValue, ok := value.(bool); ok {
			if boolValue {
				textValue = "true"
			} else {
				textValue = "false"
			}
		}
		if quote {
			return shellQuote(textValue)
		}
		return textValue
	})
}

// evaluate prüft eine Bedingung samt Wahrheitswörtern.
func evaluate(expr string, outputs *jsonv.Object) (bool, error) {
	text := resolve(strings.TrimSpace(formatText(expr)), outputs, false)
	lowered := strings.ToLower(text)
	switch lowered {
	case "pass", "wahr", "true", "ja":
		return true, nil
	case "fail", "falsch", "false", "nein":
		return false, nil
	}
	match := compareRE.FindStringSubmatch(text)
	if match == nil {
		return false, failf("Bedingung nicht lesbar: %s", expr)
	}
	left := trimQuotes(strings.TrimSpace(match[1]))
	operator := match[2]
	right := trimQuotes(strings.TrimSpace(match[3]))
	if operator == "contains" {
		return strings.Contains(left, right), nil
	}
	var first, second any = left, right
	leftNumber, leftOK := numberOrNone(left)
	rightNumber, rightOK := numberOrNone(right)
	if leftOK && rightOK {
		first, second = leftNumber, rightNumber
	}
	switch operator {
	case "==":
		return valuesEqual(first, second), nil
	case "!=":
		return !valuesEqual(first, second), nil
	}
	firstNumber, firstOK := first.(float64)
	secondNumber, secondOK := second.(float64)
	if firstOK && secondOK {
		switch operator {
		case ">":
			return firstNumber > secondNumber, nil
		case "<":
			return firstNumber < secondNumber, nil
		case ">=":
			return firstNumber >= secondNumber, nil
		case "<=":
			return firstNumber <= secondNumber, nil
		}
	}
	if _, ok := first.(float64); !ok {
		leftText, _ := first.(string)
		rightText, _ := second.(string)
		switch operator {
		case ">":
			return leftText > rightText, nil
		case "<":
			return leftText < rightText, nil
		case ">=":
			return leftText >= rightText, nil
		case "<=":
			return leftText <= rightText, nil
		}
	}
	return false, failf("Bedingung nicht lesbar: %s", expr)
}

// valuesEqual vergleicht Zahlen numerisch und Texte als Zeichenketten.
func valuesEqual(left, right any) bool {
	leftNumber, leftOK := left.(float64)
	rightNumber, rightOK := right.(float64)
	if leftOK && rightOK {
		return leftNumber == rightNumber
	}
	return left == right
}

// trimQuotes entfernt umschließende Anführungszeichen.
func trimQuotes(text string) string {
	if len(text) >= 2 && text[0] == text[len(text)-1] &&
		(text[0] == '\'' || text[0] == '"') {
		return text[1 : len(text)-1]
	}
	return text
}

// shellQuote setzt Text als sicheres Shell-Argument.
func shellQuote(text string) string {
	if text == "" {
		return "''"
	}
	safe := true
	for _, char := range text {
		if !shellSafe(char) {
			safe = false
			break
		}
	}
	if safe {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// shellSafe prüft, ob ein Zeichen ohne Quoting sicher ist.
func shellSafe(char rune) bool {
	if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' ||
		char >= '0' && char <= '9' {
		return true
	}
	return strings.ContainsRune("_@%+=:,./-", char)
}

// shellSplit zerlegt Text in Wörter nach POSIX-Regeln.
func shellSplit(text string) ([]string, error) {
	var words []string
	var current strings.Builder
	inWord := false
	index := 0
	for index < len(text) {
		char := text[index]
		switch {
		case char == ' ' || char == '\t' || char == '\n' || char == '\r':
			if inWord {
				words = append(words, current.String())
				current.Reset()
				inWord = false
			}
			index++
		case char == '\'':
			inWord = true
			index++
			for index < len(text) && text[index] != '\'' {
				current.WriteByte(text[index])
				index++
			}
			if index >= len(text) {
				return nil, fmt.Errorf("No closing quotation")
			}
			index++
		case char == '"':
			inWord = true
			index++
			for index < len(text) && text[index] != '"' {
				if text[index] == '\\' && index+1 < len(text) {
					next := text[index+1]
					if next == '"' || next == '\\' || next == '$' || next == '`' || next == '\n' {
						current.WriteByte(next)
						index += 2
						continue
					}
				}
				current.WriteByte(text[index])
				index++
			}
			if index >= len(text) {
				return nil, fmt.Errorf("No closing quotation")
			}
			index++
		case char == '\\':
			inWord = true
			if index+1 >= len(text) {
				return nil, fmt.Errorf("No escaped character")
			}
			next := text[index+1]
			if next != '\n' {
				current.WriteByte(next)
			}
			index += 2
		default:
			inWord = true
			current.WriteByte(char)
			index++
		}
	}
	if inWord {
		words = append(words, current.String())
	}
	return words, nil
}
