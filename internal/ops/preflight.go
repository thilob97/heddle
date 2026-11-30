// Nebenwirkungen jedes nativen Aufrufs: fehlenden Wächter-Auftrag anlegen und
// den Wächter-Alarm im Index veröffentlichen. Fehler bleiben folgenlos – der
// Befehl darf daran nicht scheitern.
package ops

import (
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

// Preflight legt den fehlenden Wächter-Auftrag an und veröffentlicht den
// Wächter-Alarm. Fehler bleiben folgenlos; der Befehl selbst meldet sie
// später.
func Preflight(args []string) {
	if len(args) == 0 {
		return
	}
	// Der Wächter-Auftrag berührt die Ablage nicht, wenn der Autostart aus
	// ist; der Wächter-Alarm entfällt bei `migrate` und `--dry-run`. Erst wenn
	// wirklich etwas zu tun ist, wird die Ablage angelegt (und damit auch
	// migriert).
	ensure := !skipEnsure(args) && AutostartEnabled()
	publish := !skipPublish(args)
	if !ensure && !publish {
		return
	}
	db, err := store.Open()
	if err != nil {
		// Eine fehlende Ablage wird zuerst angelegt/migriert, dann laufen die
		// Nebenwirkungen. Ohne diesen Schritt bliebe der Wächter-Auftrag beim
		// ersten Aufruf in einem frischen HEDDLE_HOME aus.
		if ensureErr := bootstrap.Ensure(); ensureErr != nil {
			// Der Befehl scheitert gleich selbst, bevor Nebenwirkungen entstehen.
			return
		}
		db, err = store.Open()
		if err != nil {
			return
		}
	}
	defer db.Close()
	if ensure {
		_, _ = EnsureInstalled(db)
	}
	if publish {
		_ = publishTickAlarm(db)
	}
}

// skipEnsure meldet, wann der Auftrag nicht über den Autostart angelegt werden
// darf: bei `heddle tick --install/--uninstall` und bei `migrate`, das die
// Ablage selbst öffnet und die tatsächlich geleistete Migration meldet.
func skipEnsure(args []string) bool {
	if args[0] == "migrate" {
		return true
	}
	return args[0] == "tick" && (hasSwitch(args[1:], "--install") ||
		hasSwitch(args[1:], "--uninstall"))
}

// skipPublish meldet `--dry-run` und `migrate`.
func skipPublish(args []string) bool {
	if args[0] == "migrate" {
		return true
	}
	return args[0] == "tick" && hasSwitch(args[1:], "--dry-run")
}

// hasSwitch erkennt einen Schalter unabhängig von seiner Stellung; nur die
// genaue Schreibweise zählt, weil alles andere der Parser nicht als Schalter
// liest.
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

// tickAlarmState liefert (last_tick, stale). Ein abgeschalteter Wächter ist
// nie stale; ein unlesbarer Zeitpunkt zählt wie „kein Tick“.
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

// publishTickAlarm veröffentlicht den Wächter-Alarm; nur der Übergang kostet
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

// alarmWant liefert den erwarteten Alarmtext: den Zeitpunkt des letzten Ticks,
// wenn er stale ist, sonst "".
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
