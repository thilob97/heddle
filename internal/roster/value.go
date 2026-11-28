// Package roster liest den Roster aus fabric.db/config.roster und bildet die
// Normalisierung der Python-CLI nach (fablib/teams.py, fablib/agents.py).
//
// Die geordneten JSON-Werte (Einfügereihenfolge, rohe Zahlenform) leben in
// internal/pyjson; hier bleiben die Namen, mit denen der Roster arbeitet.
package roster

import "github.com/thilob97/heddle/internal/pyjson"

// Kind, Value und Object sind die geordneten JSON-Werte aus pyjson.
type (
	Kind   = pyjson.Kind
	Value  = pyjson.Value
	Object = pyjson.ValueObject
)

// Die Wertarten wie in json.loads.
const (
	NullKind   = pyjson.NullKind
	BoolKind   = pyjson.BoolKind
	NumberKind = pyjson.NumberKind
	StringKind = pyjson.StringKind
	ArrayKind  = pyjson.ArrayKind
	ObjectKind = pyjson.ObjectKind
)

// Konstruktoren und Kodierung; die Umsetzung steht in internal/pyjson.
var (
	NewObject   = pyjson.NewValueObject
	String      = pyjson.String
	Integer     = pyjson.Integer
	Boolean     = pyjson.Boolean
	Nil         = pyjson.Nil
	List        = pyjson.List
	ObjectValue = pyjson.ObjectValue
	Fields      = pyjson.Fields
	StringList  = pyjson.StringList
	Decode      = pyjson.Decode
	Dump        = pyjson.Dump
	WriteJSON   = pyjson.WriteJSON
)
