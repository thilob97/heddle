package contract

import (
	_ "embed"
)

// ParserKatalog ist heddles Kommandobaum: Programm, Beschreibung, Optionen,
// Argumente und Unterbefehle. `make contract` schreibt ihn nach docs/contract/.
//
//go:embed parser.json
var parserKatalog []byte

// ParserJSON liefert den Kommandobaum als JSON.
func ParserJSON() []byte { return parserKatalog }
