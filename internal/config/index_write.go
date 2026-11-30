// Brücke für Schreiber außerhalb von internal/config: Sie brauchen am Ende
// einer Transaktion dieselbe Wirkung wie `index.rebuild()` (Lesemodell
// `index`, `meta.rev`).
package config

import "github.com/thilob97/heddle/internal/store"

// RebuildIndex schreibt das Lesemodell innerhalb einer laufenden Transaktion neu.
func RebuildIndex(db *store.DB, tx *store.Tx) error {
	return rebuildIndex(db, tx)
}
