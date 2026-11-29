// `tick` – der Stillstands-Wächter selbst, wie cli.cmd_tick ohne die
// Wächter-Schalter.
package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/ops"
	"github.com/thilob97/heddle/internal/store"
	"github.com/thilob97/heddle/internal/tick"
	"github.com/thilob97/heddle/internal/wake"
)

// runTick entspricht dem Prüflauf von cmd_tick.
func runTick(dry bool, env Env) error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	disabled, err := ops.TickDisabled(db)
	if err != nil {
		return wakeError(err)
	}
	if disabled {
		// Abgeschaltet heißt abgeschaltet: Auch der Takt des Fabric-Fensters
		// ruft `heddle tick`; er darf nichts wecken.
		fmt.Fprintln(env.Stdout,
			"Wächter aus (heddle tick --uninstall); heddle tick --install schaltet ihn ein.")
		return nil
	}
	data, err := wake.LoadRosterOptional(db)
	if err != nil {
		return wakeError(err)
	}
	var result tick.Result
	err = db.Locked(func(tx *store.Tx) error {
		result, err = tick.Run(db, tx, data, dry)
		if err != nil {
			return err
		}
		if dry || (!result.Changed && !result.IndexDirty) {
			return nil
		}
		if result.Changed {
			if _, err := tx.Exec(
				"INSERT INTO meta(key,value) VALUES (?,?) "+
					"ON CONFLICT(key) DO UPDATE SET value=excluded.value",
				"tick_alarm_shown", ""); err != nil {
				return err
			}
		}
		return lifecycle.FinishIDs(db, tx, result.IDs)
	})
	if err != nil {
		return wakeError(err)
	}
	for _, line := range result.Lines {
		fmt.Fprintln(env.Stdout, line)
	}
	if len(result.Lines) == 0 {
		fmt.Fprintln(env.Stdout, "Keine Aktion.")
	}
	return nil
}
