// Package ops bildet die verwaltenden Befehle der Python-CLI nach: Wächter
// (launchd auf macOS, systemd-Timer auf Linux), Autopilot-Steuerung,
// Pause/Fortsetzen, Alarm quittieren und
// Sicherung. Dazu gehören die Nebenwirkungen jedes Aufrufs (Wächter anlegen,
// Wächter-Alarm veröffentlichen), die fablib.cli.main vor dem Befehl erledigt.
package ops

import (
	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/store"
)

// revKeys sind die Meta-Schlüssel aus store.REV_KEYS: Ihr Schreiben zählt
// `meta.rev` hoch und schreibt das Lesemodell neu.
var revKeys = map[string]bool{
	"autopilot":       true,
	"autopilot_pause": true,
	"tick_off":        true,
}

// metaSet entspricht store.meta_set: Wert schreiben; ein Revisionsschlüssel
// zählt `meta.rev` hoch und schreibt den Index, wie es der Flush am Ende der
// Transaktion tut.
func metaSet(db *store.DB, key, value string) error {
	return db.Locked(func(tx *store.Tx) error {
		if _, err := tx.Exec(
			"INSERT INTO meta(key,value) VALUES (?,?) "+
				"ON CONFLICT(key) DO UPDATE SET value=excluded.value",
			key, value); err != nil {
			return err
		}
		if !revKeys[key] {
			return nil
		}
		if _, err := db.BumpRev(tx); err != nil {
			return err
		}
		return config.RebuildIndex(db, tx)
	})
}

// metaDelete entspricht store.meta_delete samt Revisionszähler.
func metaDelete(db *store.DB, key string) error {
	return db.Locked(func(tx *store.Tx) error {
		if _, err := tx.Exec("DELETE FROM meta WHERE key=?", key); err != nil {
			return err
		}
		if !revKeys[key] {
			return nil
		}
		if _, err := db.BumpRev(tx); err != nil {
			return err
		}
		return config.RebuildIndex(db, tx)
	})
}

// appendEvent entspricht events.append außerhalb einer laufenden Transaktion:
// Zeile schreiben und den Index neu bauen (ein Schritt `meta.rev`).
func appendEvent(db *store.DB, kind, ticket, actor, target, text, reason string) error {
	return db.Locked(func(tx *store.Tx) error {
		if err := db.AppendEvent(tx, kind, ticket, actor, target, text, reason); err != nil {
			return err
		}
		return config.RebuildIndex(db, tx)
	})
}

// hasMeta entspricht `store.meta_get(key) is not None`.
func hasMeta(db *store.DB, key string) (bool, error) {
	_, ok, err := db.MetaValue(key)
	return ok, err
}
