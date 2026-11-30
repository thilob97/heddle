// `alarm ack`: alle aktuellen Alarme quittieren und den Index neu schreiben.
package ops

import (
	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// AlarmAck quittiert die Alarme. Rückgabe: quittierte IDs und der
// Alarmzustand danach.
func AlarmAck(db *store.DB) (jsonv.Array, *jsonv.Object, error) {
	var acked jsonv.Array
	var state *jsonv.Object
	err := db.Locked(func(tx *store.Tx) error {
		ids, err := index.AckAlarms(db, tx)
		if err != nil {
			return err
		}
		acked = ids
		if err := config.RebuildIndex(db, tx); err != nil {
			return err
		}
		now, err := clock.NowMS()
		if err != nil {
			return err
		}
		state, err = index.AlarmStatus(db, now)
		return err
	})
	return acked, state, err
}
