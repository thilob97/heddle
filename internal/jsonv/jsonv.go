// Package jsonv liest und schreibt JSON mit erhaltener Schlüsselreihenfolge.
// Die Ausgabe folgt den Konventionen von encoding/json: zwei Leerzeichen
// Einrückung für die lesbare Form, keine Leerzeichen in der kompakten Form,
// UTF-8 direkt statt \u-Fluchten und keine HTML-Maskierung. Zahlen werden in
// ihrer kürzesten Darstellung geschrieben.
package jsonv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// Object ist ein JSON-Objekt mit Einfügereihenfolge. Ein erneutes Setzen
// desselben Schlüssels behält seine Position.
type Object struct {
	keys []string
	vals map[string]any
}

// Array ist eine JSON-Liste.
type Array []any

// RawNumber ist eine Zahl in bereits fertiger Schreibweise. Sie wird
// unverändert ausgegeben, damit durchgereichte Zahlen nicht neu formatiert
// werden.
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

// Delete entfernt einen Schlüssel; die Reihenfolge der übrigen bleibt.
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

// Marshal schreibt einen Wert eingerückt mit zwei Leerzeichen – ohne
// abschließenden Zeilenumbruch.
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

// MarshalCompact schreibt ohne Einrückung und ohne Leerzeichen.
func MarshalCompact(value any) ([]byte, error) {
	var out bytes.Buffer
	if err := encode(&out, value, 0, true); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// MarshalLine ist MarshalCompact mit abschließendem Zeilenumbruch.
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
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return fmt.Errorf("jsonv: %v lässt sich nicht als JSON schreiben", typed)
		}
		out.WriteString(FormatFloat(typed))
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
			}
			if !compact {
				indent(out, depth+1)
			}
			writeString(out, key)
			if compact {
				out.WriteByte(':')
			} else {
				out.WriteString(": ")
			}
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
		return fmt.Errorf("jsonv: nicht unterstützter Typ %T", value)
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

// FormatFloat schreibt eine Fließkommazahl in der kürzesten Darstellung, die
// sie wieder einliest (strconv mit Format 'g' und Präzision -1).
func FormatFloat(value float64) string {
	return strconv.FormatFloat(value, 'g', -1, 64)
}

// Quote gibt einen Text als Zeichenkette mit Anführungszeichen und
// Maskierungen zurück.
func Quote(text string) string { return strconv.Quote(text) }
