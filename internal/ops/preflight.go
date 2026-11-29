// Nebenwirkungen jedes nativen Aufrufs, wie fablib.cli.main sie vor dem
// Befehl erledigt: fehlenden launchd-Auftrag anlegen und den Wächter-Alarm im
// Index veröffentlichen. Fehler bleiben folgenlos – der Befehl darf daran
// nicht scheitern.
package ops

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/bootstrap"
	"github.com/thilob97/heddle/internal/clock"
	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/store"
)

const (
	tickAlarmMS    = 5 * 60 * 1000
	tickAlarmKey   = "tick_alarm_shown"
	publishTimeout = 500 * time.Millisecond
)

// Preflight entspricht `_ensure_tick_agent` und `_publish_tick_alarm` in
// cli.main. Nur wenn heddle den Aufruf selbst bedient; sonst erledigt es die
// Python-CLI. Liefert true, wenn dafür erst die Python-CLI migrieren müsste –
// dann gehört ihr der ganze Aufruf.
func Preflight(args []string) bool {
	if len(args) == 0 {
		return false
	}
	// Wie fablib.cli.main: `_ensure_tick_agent` berührt die Ablage nicht,
	// wenn der Autostart aus ist; `_publish_tick_alarm` entfällt bei
	// `migrate` und `--dry-run`. Erst wenn wirklich etwas zu tun ist, wird
	// die Ablage angelegt (und damit auch migriert).
	ensure := !skipEnsure(args) && AutostartEnabled()
	publish := !skipPublish(args)
	if !ensure && !publish {
		return false
	}
	db, err := store.Open()
	if err != nil {
		// Wie fablib.cli.main: eine fehlende Ablage zuerst anlegen/migrieren,
		// dann die Nebenwirkungen ausführen. Ohne diesen Schritt bliebe der
		// launchd-Auftrag beim ersten Aufruf in einem frischen FAB_HOME aus.
		if ensureErr := bootstrap.Ensure(); ensureErr != nil {
			// Nicht bedienbar: der Befehl scheitert gleich selbst, bevor
			// Nebenwirkungen entstehen.
			return false
		}
		db, err = store.Open()
		if err != nil {
			return false
		}
	}
	defer db.Close()
	if ensure {
		if _, err := EnsureInstalled(db); errors.Is(err, store.ErrDelegate) {
			return true
		}
	}
	if publish {
		if err := publishTickAlarm(db); errors.Is(err, store.ErrDelegate) {
			return true
		}
	}
	return false
}

// skipEnsure entspricht `args.install or args.uninstall`: `fab tick
// --install/--uninstall` legt den Auftrag nicht selbst über den Autostart an.
func skipEnsure(args []string) bool {
	return args[0] == "tick" && (hasSwitch(args[1:], "--install") ||
		hasSwitch(args[1:], "--uninstall"))
}

// skipPublish entspricht `--dry-run` und `func is cmd_migrate`.
func skipPublish(args []string) bool {
	if args[0] == "migrate" {
		return true
	}
	return args[0] == "tick" && hasSwitch(args[1:], "--dry-run")
}

// hasSwitch erkennt einen Schalter unabhängig von seiner Stellung; nur die
// genaue Schreibweise zählt, weil alles andere die Python-CLI parst.
func hasSwitch(args []string, name string) bool {
	for _, arg := range args {
		if arg == name {
			return true
		}
		if arg == "--" {
			return false
		}
	}
	return false
}

// tickAlarmState entspricht store.tick_alarm: (last_tick, stale). Ein
// abgeschalteter Wächter ist nie stale; ein unlesbarer Zeitpunkt zählt wie
// „kein Tick“.
func tickAlarmState(db *store.DB, now int64) (int64, bool, error) {
	raw, found, err := db.MetaValue("last_tick")
	if err != nil {
		return 0, false, err
	}
	if !found {
		return 0, false, nil
	}
	last, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, false, nil
	}
	disabled, err := TickDisabled(db)
	if err != nil {
		return 0, false, err
	}
	if disabled {
		return last, false, nil
	}
	age := now - last
	if age < 0 {
		age = 0
	}
	return last, age > tickAlarmMS, nil
}

// publishTickAlarm entspricht cli._publish_tick_alarm: nur der Übergang kostet
// einen Schreibvorgang.
func publishTickAlarm(db *store.DB) error {
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	want, err := alarmWant(db, now)
	if err != nil {
		return err
	}
	shown, _, err := db.MetaValue(tickAlarmKey)
	if err != nil {
		return err
	}
	if shown == want {
		return nil
	}
	return db.LockedTimeout(publishTimeout, func(tx *store.Tx) error {
		moment, err := clock.NowMS()
		if err != nil {
			return err
		}
		fresh, err := alarmWant(db, moment)
		if err != nil {
			return err
		}
		current, _, err := db.MetaValue(tickAlarmKey)
		if err != nil {
			return err
		}
		if current == fresh {
			return nil
		}
		if _, err := tx.Exec(
			"INSERT INTO meta(key,value) VALUES (?,?) "+
				"ON CONFLICT(key) DO UPDATE SET value=excluded.value",
			tickAlarmKey, fresh); err != nil {
			return err
		}
		return config.RebuildIndex(db, tx)
	})
}

// alarmWant entspricht `str(state["last_tick"]) if state["stale"] else ""`.
func alarmWant(db *store.DB, now int64) (string, error) {
	last, stale, err := tickAlarmState(db, now)
	if err != nil {
		return "", err
	}
	if !stale {
		return "", nil
	}
	return strconv.FormatInt(last, 10), nil
}
