// Package roster liest den Roster aus heddle.db/config.roster und
// normalisiert ihn (Fabrics, Blaupausen, Teams, Agenten).
//
// Die geordneten JSON-Werte (Einfügereihenfolge, rohe Zahlenform) leben in
// internal/jsonv; hier bleiben die Namen, mit denen der Roster arbeitet.
package roster

import "github.com/thilob97/heddle/internal/jsonv"

// Kind, Value und Object sind die geordneten JSON-Werte aus jsonv.
type (
	Kind   = jsonv.Kind
	Value  = jsonv.Value
	Object = jsonv.ValueObject
)

// Die Wertarten eines JSON-Dokuments.
const (
	NullKind   = jsonv.NullKind
	BoolKind   = jsonv.BoolKind
	NumberKind = jsonv.NumberKind
	StringKind = jsonv.StringKind
	ArrayKind  = jsonv.ArrayKind
	ObjectKind = jsonv.ObjectKind
)

// Konstruktoren und Kodierung; die Umsetzung steht in internal/jsonv.
var (
	NewObject   = jsonv.NewValueObject
	String      = jsonv.String
	Integer     = jsonv.Integer
	Boolean     = jsonv.Boolean
	Nil         = jsonv.Nil
	List        = jsonv.List
	ObjectValue = jsonv.ObjectValue
	Fields      = jsonv.Fields
	StringList  = jsonv.StringList
	Decode      = jsonv.Decode
	Dump        = jsonv.Dump
	WriteJSON   = jsonv.WriteJSON
)
