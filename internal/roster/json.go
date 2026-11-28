// Package roster liest den Roster aus fabric.db/config.roster und bildet die
// Normalisierung der Python-CLI nach (fablib/teams.py, fablib/agents.py).
//
// Die Python-CLI gibt JSON mit json.dumps(..., ensure_ascii=False, indent=2)
// aus; dabei bleiben Schlüsselreihenfolge und Zahlenform erhalten. Value
// bildet das ab: Objekte behalten ihre Einfügereihenfolge, Zahlen ihre
// Python-Schreibweise (Ganzzahl oder Gleitkomma).
package roster

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/store"
)

// Kind ist die Art eines JSON-Werts.
type Kind uint8

// Die Arten entsprechen den Werten, die json.loads in Python liefert.
const (
	NullKind Kind = iota
	BoolKind
	NumberKind
	StringKind
	ArrayKind
	ObjectKind
)

// Value ist ein JSON-Wert mit Python-Form.
type Value struct {
	Kind  Kind
	Text  string  // Inhalt eines Strings oder Zahl in Python-Schreibweise
	Flag  bool    // Wert eines Schalters
	Items []Value // Elemente einer Liste
	Obj   *Object // Felder eines Objekts
}

// Object ist ein JSON-Objekt in Einfügereihenfolge.
type Object struct {
	keys []string
	vals map[string]Value
}

// NewObject liefert ein leeres Objekt.
func NewObject() *Object { return &Object{vals: map[string]Value{}} }

// Len zählt die Felder.
func (o *Object) Len() int { return len(o.keys) }

// Keys liefert die Feldnamen in Einfügereihenfolge.
func (o *Object) Keys() []string { return o.keys }

// Get liest ein Feld; das zweite Ergebnis meldet, ob es existiert.
func (o *Object) Get(key string) (Value, bool) {
	value, ok := o.vals[key]
	return value, ok
}

// GetOr liest ein Feld wie `dict.get`: fehlt es, kommt null.
func (o *Object) GetOr(key string) Value {
	if value, ok := o.vals[key]; ok {
		return value
	}
	return Value{Kind: NullKind}
}

// Set schreibt ein Feld; ein vorhandener Schlüssel behält seine Position.
func (o *Object) Set(key string, value Value) {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = value
}

// Clone kopiert das Objekt flach wie `dict(entry)`.
func (o *Object) Clone() *Object {
	copied := &Object{keys: append([]string(nil), o.keys...), vals: make(map[string]Value, len(o.vals))}
	for key, value := range o.vals {
		copied.vals[key] = value
	}
	return copied
}

// String baut einen String-Wert.
func String(text string) Value { return Value{Kind: StringKind, Text: text} }

// Integer baut einen Ganzzahl-Wert.
func Integer(number int) Value { return Value{Kind: NumberKind, Text: strconv.Itoa(number)} }

// Boolean baut einen Schalter-Wert.
func Boolean(flag bool) Value { return Value{Kind: BoolKind, Flag: flag} }

// Nil baut null.
func Nil() Value { return Value{Kind: NullKind} }

// List baut eine Liste; nil wird zur leeren Liste.
func List(items []Value) Value {
	if items == nil {
		items = []Value{}
	}
	return Value{Kind: ArrayKind, Items: items}
}

// ObjectValue verpackt ein Objekt als Wert.
func ObjectValue(object *Object) Value { return Value{Kind: ObjectKind, Obj: object} }

// Fields baut ein Objekt aus Schlüssel/Wert-Paaren.
func Fields(pairs ...any) Value {
	object := NewObject()
	for index := 0; index+1 < len(pairs); index += 2 {
		object.Set(pairs[index].(string), pairs[index+1].(Value))
	}
	return ObjectValue(object)
}

// StringList baut eine Liste aus Strings.
func StringList(items []string) Value {
	values := make([]Value, len(items))
	for index, item := range items {
		values[index] = String(item)
	}
	return List(values)
}

// IsList meldet, ob der Wert eine Liste ist.
func (v Value) IsList() bool { return v.Kind == ArrayKind }

// IsObject meldet, ob der Wert ein Objekt ist.
func (v Value) IsObject() bool { return v.Kind == ObjectKind }

// ItemsOrNil liefert die Elemente einer Liste; alles andere ergibt nichts.
func (v Value) ItemsOrNil() []Value {
	if v.Kind != ArrayKind {
		return nil
	}
	return v.Items
}

// PyStr entspricht str(v) für skalare Werte. Objekte und Listen lehnt es ab,
// weil Python sie in eigener Syntax ausgeben würde; der Aufruf geht dann an
// die Python-CLI.
func (v Value) PyStr() (string, error) {
	switch v.Kind {
	case StringKind, NumberKind:
		return v.Text, nil
	case BoolKind:
		if v.Flag {
			return "True", nil
		}
		return "False", nil
	case NullKind:
		return "None", nil
	}
	return "", store.ErrDelegate
}

// Truthy entspricht der Wahrheitsprüfung von Python.
func (v Value) Truthy() bool {
	switch v.Kind {
	case BoolKind:
		return v.Flag
	case NumberKind:
		return numberTruthy(v.Text)
	case StringKind:
		return v.Text != ""
	case ArrayKind:
		return len(v.Items) > 0
	case ObjectKind:
		return v.Obj != nil && v.Obj.Len() > 0
	}
	return false
}

// numberTruthy prüft eine Zahl in Python-Schreibweise auf „nicht null“.
func numberTruthy(text string) bool {
	if strings.ContainsAny(text, ".eE") {
		value, err := strconv.ParseFloat(text, 64)
		return err == nil && value != 0
	}
	return text != "0"
}

// Decode liest JSON wie json.loads: Objektfelder in Dokumentreihenfolge,
// Zahlen als Ganzzahl oder Gleitkomma.
func Decode(data []byte) (Value, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := decodeValue(decoder)
	if err != nil {
		return Value{}, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Value{}, errors.New("JSON endet nicht nach dem Wert")
	}
	return value, nil
}

func decodeValue(decoder *json.Decoder) (Value, error) {
	token, err := decoder.Token()
	if err != nil {
		return Value{}, err
	}
	switch raw := token.(type) {
	case json.Delim:
		switch raw {
		case '{':
			object := NewObject()
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return Value{}, err
				}
				key, ok := keyToken.(string)
				if !ok {
					return Value{}, errors.New("Objektschlüssel ist kein String")
				}
				value, err := decodeValue(decoder)
				if err != nil {
					return Value{}, err
				}
				object.Set(key, value)
			}
			if _, err := decoder.Token(); err != nil {
				return Value{}, err
			}
			return ObjectValue(object), nil
		case '[':
			items := []Value{}
			for decoder.More() {
				item, err := decodeValue(decoder)
				if err != nil {
					return Value{}, err
				}
				items = append(items, item)
			}
			if _, err := decoder.Token(); err != nil {
				return Value{}, err
			}
			return List(items), nil
		}
		return Value{}, errors.New("unerwartetes Trennzeichen")
	case string:
		return String(raw), nil
	case json.Number:
		return numberFromText(string(raw))
	case bool:
		return Boolean(raw), nil
	case nil:
		return Nil(), nil
	}
	return Value{}, errors.New("unbekannter JSON-Wert")
}

// numberFromText hält die Python-Form einer Zahl fest.
func numberFromText(text string) (Value, error) {
	if !strings.ContainsAny(text, ".eE") {
		number, ok := new(big.Int).SetString(text, 10)
		if !ok {
			return Value{}, errors.New("ungültige Ganzzahl")
		}
		return Value{Kind: NumberKind, Text: number.String()}, nil
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return Value{}, err
	}
	return Value{Kind: NumberKind, Text: pyFloat(value)}, nil
}

// pyFloat formatiert wie Pythons repr(): Festkomma für kleine Exponenten,
// sonst wissenschaftlich mit mindestens zweistelligem Exponenten.
func pyFloat(value float64) string {
	switch {
	case math.IsInf(value, 1):
		return "Infinity"
	case math.IsInf(value, -1):
		return "-Infinity"
	case math.IsNaN(value):
		return "NaN"
	}
	// "d.dddde±xx": kürzeste Darstellung, die wieder denselben Wert ergibt.
	scientific := strconv.FormatFloat(value, 'e', -1, 64)
	mantissa, exponentText, _ := strings.Cut(scientific, "e")
	exponent, _ := strconv.Atoi(exponentText)
	negative := strings.HasPrefix(mantissa, "-")
	mantissa = strings.TrimPrefix(mantissa, "-")
	digits := strings.Replace(mantissa, ".", "", 1)
	if exponent >= -4 && exponent < 16 {
		point := exponent + 1
		var fixed string
		switch {
		case point <= 0:
			fixed = "0." + strings.Repeat("0", -point) + digits
		case point >= len(digits):
			fixed = digits + strings.Repeat("0", point-len(digits)) + ".0"
		default:
			fixed = digits[:point] + "." + digits[point:]
		}
		if negative {
			fixed = "-" + fixed
		}
		return fixed
	}
	if negative {
		mantissa = "-" + mantissa
	}
	return mantissa + "e" + exponentText
}

// Dump formatiert wie json.dumps(value, ensure_ascii=False, indent=2).
func Dump(value Value) []byte {
	var buffer bytes.Buffer
	writeValue(&buffer, value, 0)
	return buffer.Bytes()
}

// WriteJSON schreibt Dump mit abschließendem Zeilenumbruch wie `print`.
func WriteJSON(writer io.Writer, value Value) error {
	_, err := writer.Write(append(Dump(value), '\n'))
	return err
}

func writeValue(buffer *bytes.Buffer, value Value, depth int) {
	switch value.Kind {
	case BoolKind:
		if value.Flag {
			buffer.WriteString("true")
		} else {
			buffer.WriteString("false")
		}
	case NumberKind:
		buffer.WriteString(value.Text)
	case StringKind:
		writeString(buffer, value.Text)
	case ArrayKind:
		if len(value.Items) == 0 {
			buffer.WriteString("[]")
			return
		}
		buffer.WriteString("[\n")
		for index, item := range value.Items {
			writeIndent(buffer, depth+1)
			writeValue(buffer, item, depth+1)
			if index < len(value.Items)-1 {
				buffer.WriteByte(',')
			}
			buffer.WriteByte('\n')
		}
		writeIndent(buffer, depth)
		buffer.WriteByte(']')
	case ObjectKind:
		if value.Obj == nil || value.Obj.Len() == 0 {
			buffer.WriteString("{}")
			return
		}
		buffer.WriteString("{\n")
		for index, key := range value.Obj.keys {
			writeIndent(buffer, depth+1)
			writeString(buffer, key)
			buffer.WriteString(": ")
			writeValue(buffer, value.Obj.vals[key], depth+1)
			if index < value.Obj.Len()-1 {
				buffer.WriteByte(',')
			}
			buffer.WriteByte('\n')
		}
		writeIndent(buffer, depth)
		buffer.WriteByte('}')
	default:
		buffer.WriteString("null")
	}
}

func writeIndent(buffer *bytes.Buffer, depth int) {
	buffer.WriteString(strings.Repeat("  ", depth))
}

// writeString maskiert wie json.dumps(..., ensure_ascii=False): nur
// Anführungszeichen, Backslash und Steuerzeichen, alles andere roh.
func writeString(buffer *bytes.Buffer, text string) {
	buffer.WriteByte('"')
	for _, runeValue := range text {
		switch runeValue {
		case '"':
			buffer.WriteString(`\"`)
		case '\\':
			buffer.WriteString(`\\`)
		case '\n':
			buffer.WriteString(`\n`)
		case '\r':
			buffer.WriteString(`\r`)
		case '\t':
			buffer.WriteString(`\t`)
		case '\b':
			buffer.WriteString(`\b`)
		case '\f':
			buffer.WriteString(`\f`)
		default:
			if runeValue < 0x20 {
				buffer.WriteString(`\u00`)
				buffer.WriteByte("0123456789abcdef"[runeValue>>4])
				buffer.WriteByte("0123456789abcdef"[runeValue&0xf])
				continue
			}
			buffer.WriteRune(runeValue)
		}
	}
	buffer.WriteByte('"')
}
