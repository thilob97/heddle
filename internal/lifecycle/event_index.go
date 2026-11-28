// Ein Ereignis ohne Ticketänderung schreiben: wie store.event_append außerhalb
// einer Transaktion baut es das Lesemodell `index` neu und bumpt `meta.rev`.
package lifecycle

import (
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// AppendStandaloneEvent entspricht events.append außerhalb einer Transaktion.
func AppendStandaloneEvent(db *store.DB, kind, ticket, actor, target, text, reason string) error {
	return db.Locked(func(tx *store.Tx) error {
		if err := db.AppendEvent(tx, kind, ticket, actor, target, text, reason); err != nil {
			return err
		}
		return rebuildIndex(db, tx)
	})
}

// rebuildIndex entspricht `index.rebuild()` und dem Rev-Schritt in
// _flush_read_models.
func rebuildIndex(db *store.DB, tx *store.Tx) error {
	payload, err := index.Build(db)
	if err != nil {
		return err
	}
	line, err := pyjson.MarshalLine(payload)
	if err != nil {
		return err
	}
	if err := db.WriteReadModel(tx, store.ReadModelKeyIndex, line); err != nil {
		return err
	}
	_, err = db.BumpRev(tx)
	return err
}
