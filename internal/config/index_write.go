// Brücke für Schreiber außerhalb von internal/config: Sie brauchen am Ende
// einer Transaktion dieselbe Wirkung wie `index.rebuild()` in der Python-CLI
// (Migration des Rosters, Lesemodell `index`, `meta.rev`).
package config

import "github.com/thilob97/heddle/internal/store"

// RebuildIndex entspricht index.rebuild innerhalb einer laufenden Transaktion.
func RebuildIndex(db *store.DB, tx *store.Tx) error {
	return rebuildIndex(db, tx)
}
