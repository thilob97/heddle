// Der Befehlskatalog aus docs/contract/commands.json. Die Datei ist eine
// exakte Kopie des Vertrags; `TestCatalogMatchesContract` hält beide gleich.
package contract

import (
	_ "embed"
	"encoding/json"
	"errors"
)

//go:embed commands.json
var catalogJSON []byte

// Catalog liefert die Bytes des Katalogs, wie `heddle commands --json` sie
// ausgibt (einzeilig, mit abschließendem Zeilenumbruch).
func Catalog() []byte { return catalogJSON }

// Entry ist ein Befehl im Katalog, soweit die Textausgabe ihn braucht.
type Entry struct {
	Path []string `json:"path"`
	Help string   `json:"help"`
}

// Entries liest den Katalog in Reihenfolge.
func Entries() ([]Entry, error) {
	var entries []Entry
	if err := json.Unmarshal(catalogJSON, &entries); err != nil {
		return nil, errors.New("Befehlskatalog ist kein gültiges JSON: " + err.Error())
	}
	return entries, nil
}
