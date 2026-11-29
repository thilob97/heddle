// Package pyjson liest und schreibt JSON so, wie die Python-CLI es tut:
// Schlüsselreihenfolge bleibt erhalten, Umlaute bleiben unescaped, Zahlen
// werden wie `json.dumps(..., ensure_ascii=False, indent=2)` formatiert.
// Die Python-Ablage schreibt ihre Tickets selbst als JSON; ohne erhaltene
// Reihenfolge wäre `show --json` nicht byte-gleich.
package pyjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Object ist ein JSON-Objekt mit Einfügereihenfolge. Ein erneutes Setzen
// desselben Schlüssels behält – wie ein Python-dict – seine Position.
type Object struct {
	keys []string
	vals map[string]any
}

// Array ist eine JSON-Liste.
type Array []any

// RawNumber ist eine Zahl in bereits fertiger Python-Schreibweise. Das Roster
// reicht Zahlen aus seinem JSON so durch, ohne sie neu zu formatieren.
type RawNumber string

// New erzeugt ein leeres Objekt.
func New() *Object { return &Object{vals: map[string]any{}} }

// Set schreibt einen Wert und liefert das Objekt für Kettenaufrufe.
func (o *Object) Set(key string, value any) *Object {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = value
	return o
}

// Get liest einen Wert; der zweite Wert meldet, ob der Schlüssel existiert.
func (o *Object) Get(key string) (any, bool) {
	if o == nil {
		return nil, false
	}
	value, ok := o.vals[key]
	return value, ok
}

// Has meldet, ob ein Schlüssel existiert (auch mit null-Wert).
func (o *Object) Has(key string) bool {
	if o == nil {
		return false
	}
	_, ok := o.vals[key]
	return ok
}

// Delete entfernt einen Schlüssel wie `dict.pop`; die Reihenfolge der übrigen
// Schlüssel bleibt erhalten.
func (o *Object) Delete(key string) {
	if o == nil {
		return
	}
	if _, ok := o.vals[key]; !ok {
		return
	}
	delete(o.vals, key)
	for index, existing := range o.keys {
		if existing == key {
			o.keys = append(o.keys[:index], o.keys[index+1:]...)
			return
		}
	}
}

// Keys liefert die Schlüssel in Einfügereihenfolge.
func (o *Object) Keys() []string {
	if o == nil {
		return nil
	}
	return append([]string(nil), o.keys...)
}

// Len zählt die Schlüssel.
func (o *Object) Len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// Parse liest JSON in Object/Array/primitives. Ganzzahlen bleiben int64,
// Fließkommazahlen float64.
func Parse(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return nil, errors.New("JSON: weitere Daten nach dem Wert")
		}
		return nil, err
	}
	return value, nil
}

func parseValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch typed := token.(type) {
	case json.Delim:
		switch typed {
		case '{':
			object := New()
			for dec.More() {
				keyToken, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := keyToken.(string)
				if !ok {
					return nil, errors.New("JSON: Schlüssel ist keine Zeichenkette")
				}
				value, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				object.Set(key, value)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return object, nil
		case '[':
			var array Array
			for dec.More() {
				value, err := parseValue(dec)
				if err != nil {
					return nil, err
				}
				array = append(array, value)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			if array == nil {
				array = Array{}
			}
			return array, nil
		}
		return nil, fmt.Errorf("JSON: unerwartetes Zeichen %q", typed)
	case json.Number:
		text := typed.String()
		if !strings.ContainsAny(text, ".eE") {
			if value, err := strconv.ParseInt(text, 10, 64); err == nil {
				return value, nil
			}
		}
		value, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, err
		}
		return value, nil
	}
	return token, nil
}

// Marshal schreibt einen Wert wie `json.dumps(value, ensure_ascii=False,
// indent=2)` – ohne abschließenden Zeilenumbruch.
func Marshal(value any) ([]byte, error) {
	var out bytes.Buffer
	if err := encode(&out, value, 0, false); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// MarshalString ist Marshal als Zeichenkette.
func MarshalString(value any) (string, error) {
	data, err := Marshal(value)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// MarshalCompact schreibt wie `json.dumps(value, ensure_ascii=False)`: ohne
// Einrückung, mit den Trennzeichen ", " und ": ".
func MarshalCompact(value any) ([]byte, error) {
	var out bytes.Buffer
	if err := encode(&out, value, 0, true); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// MarshalLine ist MarshalCompact mit abschließendem Zeilenumbruch wie
// store._json_line (`json.dumps(...) + "\n"`).
func MarshalLine(value any) (string, error) {
	data, err := MarshalCompact(value)
	if err != nil {
		return "", err
	}
	return string(data) + "\n", nil
}

func indent(out *bytes.Buffer, depth int) {
	out.WriteByte('\n')
	out.WriteString(strings.Repeat("  ", depth))
}

func encode(out *bytes.Buffer, value any, depth int, compact bool) error {
	switch typed := value.(type) {
	case nil:
		out.WriteString("null")
	case bool:
		if typed {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case string:
		writeString(out, typed)
	case RawNumber:
		out.WriteString(string(typed))
	case int:
		out.WriteString(strconv.Itoa(typed))
	case int64:
		out.WriteString(strconv.FormatInt(typed, 10))
	case int32:
		out.WriteString(strconv.FormatInt(int64(typed), 10))
	case uint64:
		out.WriteString(strconv.FormatUint(typed, 10))
	case float64:
		out.WriteString(Float(typed))
	case Value:
		if err := encode(out, typed.asAny(), depth, compact); err != nil {
			return err
		}
	case *ValueObject:
		if typed == nil {
			out.WriteString("null")
			return nil
		}
		if err := encode(out, typed.asAny(), depth, compact); err != nil {
			return err
		}
	case *Object:
		if typed == nil || typed.Len() == 0 {
			out.WriteString("{}")
			return nil
		}
		out.WriteByte('{')
		for index, key := range typed.keys {
			if index > 0 {
				out.WriteByte(',')
				if compact {
					out.WriteByte(' ')
				}
			}
			if !compact {
				indent(out, depth+1)
			}
			writeString(out, key)
			out.WriteString(": ")
			if err := encode(out, typed.vals[key], depth+1, compact); err != nil {
				return err
			}
		}
		if !compact {
			indent(out, depth)
		}
		out.WriteByte('}')
	case Array:
		if len(typed) == 0 {
			out.WriteString("[]")
			return nil
		}
		out.WriteByte('[')
		for index, item := range typed {
			if index > 0 {
				out.WriteByte(',')
				if compact {
					out.WriteByte(' ')
				}
			}
			if !compact {
				indent(out, depth+1)
			}
			if err := encode(out, item, depth+1, compact); err != nil {
				return err
			}
		}
		if !compact {
			indent(out, depth)
		}
		out.WriteByte(']')
	case []any:
		if err := encode(out, Array(typed), depth, compact); err != nil {
			return err
		}
	default:
		return fmt.Errorf("pyjson: nicht unterstützter Typ %T", value)
	}
	return nil
}

func writeString(out *bytes.Buffer, text string) {
	out.WriteByte('"')
	for _, runeValue := range text {
		switch runeValue {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		default:
			if runeValue < 0x20 {
				fmt.Fprintf(out, `\u%04x`, runeValue)
				continue
			}
			out.WriteRune(runeValue)
		}
	}
	out.WriteByte('"')
}

// Float formatiert wie Pythons repr(float): kürzeste Darstellung, mit
// wissenschaftlicher Schreibweise ab 1e16 und unter 1e-4, sonst Dezimalform
// mit angehängtem „.0“ für ganze Werte.
func Float(value float64) string {
	switch {
	case math.IsNaN(value):
		return "NaN"
	case math.IsInf(value, 1):
		return "Infinity"
	case math.IsInf(value, -1):
		return "-Infinity"
	}
	sign := ""
	if math.Signbit(value) {
		sign = "-"
		value = -value
	}
	if value == 0 {
		return sign + "0.0"
	}
	raw := strconv.FormatFloat(value, 'e', -1, 64)
	mantissa, exponentText, _ := strings.Cut(raw, "e")
	exponent, err := strconv.Atoi(exponentText)
	if err != nil {
		return raw
	}
	digits := strings.Replace(mantissa, ".", "", 1)
	if exponent < -4 || exponent >= 16 {
		text := digits[:1]
		if len(digits) > 1 {
			text += "." + digits[1:]
		}
		signText := "+"
		if exponent < 0 {
			signText = "-"
			exponent = -exponent
		}
		return sign + text + "e" + signText + fmt.Sprintf("%02d", exponent)
	}
	if exponent >= 0 {
		if len(digits) <= exponent+1 {
			return sign + digits + strings.Repeat("0", exponent+1-len(digits)) + ".0"
		}
		return sign + digits[:exponent+1] + "." + digits[exponent+1:]
	}
	return sign + "0." + strings.Repeat("0", -exponent-1) + digits
}

// Repr formatiert eine Zeichenkette wie Pythons repr(): bevorzugt einfache
// Anführungszeichen, wechselt bei enthaltenem ' zu doppelten.
func Repr(text string) string {
	quote := "'"
	if strings.Contains(text, "'") && !strings.Contains(text, `"`) {
		quote = `"`
	}
	var out strings.Builder
	out.WriteString(quote)
	for _, runeValue := range text {
		switch runeValue {
		case '\\':
			out.WriteString(`\\`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if runeValue == rune(quote[0]) {
				out.WriteByte('\\')
				out.WriteRune(runeValue)
				continue
			}
			if runeValue < 0x20 || runeValue == 0x7f {
				fmt.Fprintf(&out, `\x%02x`, runeValue)
				continue
			}
			if runeValue == utf8.RuneError {
				out.WriteString(`\ufffd`)
				continue
			}
			out.WriteRune(runeValue)
		}
	}
	out.WriteString(quote)
	return out.String()
}

// SyntaxErrorMessage bildet den Wortlaut von json.JSONDecodeError für
// Syntaxfehler, die Go als *json.SyntaxError meldet. Ein leerer Text heißt:
// Fall unbekannt; dann übernimmt die Python-CLI die Meldung.
func SyntaxErrorMessage(data []byte, err error) string {
	if err == nil {
		return ""
	}
	// Der Decoder verliert die genaue Fehlerstelle; json.Unmarshal nennt sie.
	var probe any
	var syntax *json.SyntaxError
	if !errors.As(json.Unmarshal(data, &probe), &syntax) {
		return ""
	}
	text := syntax.Error()
	var message string
	switch {
	case strings.Contains(text, "looking for beginning of value"):
		message = "Expecting value"
	case strings.Contains(text, "looking for beginning of object key string"):
		message = "Expecting property name enclosed in double quotes"
	case strings.Contains(text, "after object key:value pair"):
		message = "Expecting ',' delimiter"
	case strings.Contains(text, "after object key"):
		message = "Expecting ':' delimiter"
	case strings.Contains(text, "after array element"):
		message = "Expecting ',' delimiter"
	case strings.Contains(text, "after top-level value"):
		message = "Extra data"
	case strings.Contains(text, "in string escape code"):
		message = `Invalid \escape`
	case strings.Contains(text, "in string literal"):
		message = "Invalid control character at"
	default:
		return ""
	}
	offset := int(syntax.Offset) - 1
	if strings.Contains(text, "in string escape code") {
		offset--
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(data) {
		offset = len(data)
	}
	line, column, char := jsonPosition(data[:offset])
	return fmt.Sprintf("%s: line %d column %d (char %d)", message, line, column, char)
}

// jsonPosition zählt Zeile, Spalte und Zeichen wie Pythons Decoder.
func jsonPosition(data []byte) (line, column, char int) {
	line, column = 1, 1
	for index := 0; index < len(data); {
		r, size := utf8.DecodeRune(data[index:])
		if r == '\n' {
			line++
			column = 1
		} else {
			column++
		}
		index += size
		char++
	}
	return line, column, char
}
