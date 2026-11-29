package contract

import (
	_ "embed"
)

// ParserKatalog ist heddles argparse-Baum (prog, Beschreibung, Aktionen,
// Unterbefehle). `make contract` schreibt ihn nach docs/contract/.
//
//go:embed parser.json
var parserKatalog []byte

// ParserJSON liefert den argparse-Baum als JSON.
func ParserJSON() []byte { return parserKatalog }
