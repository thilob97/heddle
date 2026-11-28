// Das geordnete JSON-Wertmodell für Stellen, die Zahlen in ihrer
// Python-Schreibweise durchreichen müssen (Roster, Team- und
// Blaupausenfelder). Objekte behalten ihre Einfügereihenfolge, Zahlen ihre
// rohe Form; geschrieben wird über denselben Encoder wie Marshal.
package pyjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/delegate"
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
	Text  string       // Inhalt eines Strings oder Zahl in Python-Schreibweise
	Flag  bool         // Wert eines Schalters
	Items []Value      // Elemente einer Liste
	Obj   *ValueObject // Felder eines Objekts
}

// ValueObject ist ein JSON-Objekt in Einfügereihenfolge.
type ValueObject struct {
	keys []string
	vals map[string]Value
}

// NewValueObject liefert ein leeres Objekt.
func NewValueObject() *ValueObject { return &ValueObject{vals: map[string]Value{}} }

// Len zählt die Felder.
func (o *ValueObject) Len() int { return len(o.keys) }

// Keys liefert die Feldnamen in Einfügereihenfolge.
func (o *ValueObject) Keys() []string { return o.keys }

// Get liest ein Feld; das zweite Ergebnis meldet, ob es existiert.
func (o *ValueObject) Get(key string) (Value, bool) {
	value, ok := o.vals[key]
	return value, ok
}

// GetOr liest ein Feld wie `dict.get`: fehlt es, kommt null.
func (o *ValueObject) GetOr(key string) Value {
	if value, ok := o.vals[key]; ok {
		return value
	}
	return Value{Kind: NullKind}
}

// At liest ein Feld ohne Existenzprüfung; fehlt es, kommt null.
func (o *ValueObject) At(key string) Value { return o.vals[key] }

// Set schreibt ein Feld; ein vorhandener Schlüssel behält seine Position.
func (o *ValueObject) Set(key string, value Value) {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = value
}

// Clone kopiert das Objekt flach wie `dict(entry)`.
func (o *ValueObject) Clone() *ValueObject {
	copied := &ValueObject{keys: append([]string(nil), o.keys...), vals: make(map[string]Value, len(o.vals))}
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
func ObjectValue(object *ValueObject) Value { return Value{Kind: ObjectKind, Obj: object} }

// Fields baut ein Objekt aus Schlüssel/Wert-Paaren.
func Fields(pairs ...any) Value {
	object := NewValueObject()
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
	return "", delegate.Err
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
			object := NewValueObject()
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
	return Value{Kind: NumberKind, Text: Float(value)}, nil
}

// Dump formatiert wie json.dumps(value, ensure_ascii=False, indent=2).
func Dump(value Value) []byte {
	data, err := Marshal(value)
	if err != nil {
		return nil
	}
	return data
}

// WriteJSON schreibt Dump mit abschließendem Zeilenumbruch wie `print`.
func WriteJSON(writer io.Writer, value Value) error {
	_, err := writer.Write(append(Dump(value), '\n'))
	return err
}

// asAny bildet den geordneten Wert auf das Wertmodell von Marshal ab; Zahlen
// bleiben als RawNumber in ihrer rohen Python-Form erhalten.
func (v Value) asAny() any {
	switch v.Kind {
	case BoolKind:
		return v.Flag
	case NumberKind:
		return RawNumber(v.Text)
	case StringKind:
		return v.Text
	case ArrayKind:
		items := make(Array, 0, len(v.Items))
		for _, item := range v.Items {
			items = append(items, item.asAny())
		}
		return items
	case ObjectKind:
		if v.Obj == nil {
			return New()
		}
		return v.Obj.asAny()
	}
	return nil
}

func (o *ValueObject) asAny() *Object {
	out := New()
	for _, key := range o.keys {
		out.Set(key, o.vals[key].asAny())
	}
	return out
}
