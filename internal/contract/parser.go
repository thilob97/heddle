package contract

import (
	_ "embed"
)

// ParserKatalog ist der argparse-Baum der Python-CLI (prog, Beschreibung,
// Aktionen, Unterbefehle). Er wird mit `make contract` erzeugt.
//
//go:embed parser.json
var parserKatalog []byte

// ParserJSON liefert den argparse-Baum als JSON.
func ParserJSON() []byte { return parserKatalog }
