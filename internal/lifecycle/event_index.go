// Ein Ereignis ohne Ticketänderung schreiben: Das Lesemodell `index` wird neu
// gebaut und `meta.rev` hochgezählt.
package lifecycle

import (
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// AppendStandaloneEvent schreibt ein Ereignis außerhalb einer
// Ticketänderung.
func AppendStandaloneEvent(db *store.DB, kind, ticket, actor, target, text, reason string) error {
	return db.Locked(func(tx *store.Tx) error {
		if err := db.AppendEvent(tx, kind, ticket, actor, target, text, reason); err != nil {
			return err
		}
		return rebuildIndex(db, tx)
	})
}

// rebuildIndex baut das Lesemodell `index` und zählt `meta.rev` hoch.
func rebuildIndex(db *store.DB, tx *store.Tx) error {
	payload, err := index.Build(db)
	if err != nil {
		return err
	}
	line, err := jsonv.MarshalLine(payload)
	if err != nil {
		return err
	}
	if err := db.WriteReadModel(tx, store.ReadModelKeyIndex, line); err != nil {
		return err
	}
	_, err = db.BumpRev(tx)
	return err
}
